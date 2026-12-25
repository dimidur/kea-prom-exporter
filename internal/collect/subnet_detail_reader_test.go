package collect

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for subnet_detail_reader.go: subnet identity with user-context, read
// over as many reads as each read's deadline needs, and resumed after a
// failed command. The timing tests run in a synctest bubble, whose
// clock moves only when every goroutine in it is blocked; each subnet4-get
// there takes 250 ms, detailCallTime.

// detailedSubnets are the subnets a whole read of the captures gives: each
// listed subnet, with its network from subnet4-list and its user-context
// from subnet4-get.
var detailedSubnets = []subnetView{
	{1, "192.0.2.0/24", "", map[string]any{
		"owner": map[string]any{"team": "compat"}, "rack-id": "r1", "rack.id": "r2", "site": "lab", "vlan": json.Number("30"),
	}},
	{2, "198.18.0.0/20", "", nil},
	{3, "203.0.113.0/26", "compat-net", map[string]any{"comment": "first in network"}},
	{4, "203.0.113.64/26", "compat-net", nil},
}

// wholeDetailRead is what a read of every listed subnet sends.
var wholeDetailRead = []string{cmdConfigHashGet, cmdSubnet4List, cmdSubnet4Get, cmdSubnet4Get, cmdSubnet4Get, cmdSubnet4Get}

// commandsAfter returns the commands kea received after its first sent.
func commandsAfter(kea *subnetKea, sent int) []string { return kea.Commands()[sent:] }

func TestTheDetailReaderReadsEachListedSubnetsContextWithItsListedNetwork(t *testing.T) {
	// subnet4-get is the only command that carries a subnet's user-context,
	// and it leaves out the shared network, which only subnet4-list gives,
	// so each subnet's identity joins the two.

	// Arrange
	kea := newSubnetKea(t)
	recorder := newOutcomeRecorder(kea, subnetCommands)
	var reader subnetDetailReader

	// Act
	read, err := reader.read(t.Context(), recorder, "")

	// Assert
	if err != nil || read.state != subnetReadDone || read.hash != capturedConfigHash {
		t.Fatalf("read = state %v, hash %q, %v; want done, %q, nil", read.state, read.hash, err, capturedConfigHash)
	}
	if views := viewsOf(t, read.subnets); !reflect.DeepEqual(views, detailedSubnets) {
		t.Errorf("read %+v, want %+v", views, detailedSubnets)
	}
	if sent := kea.Commands(); !slices.Equal(sent, wholeDetailRead) {
		t.Errorf("sent %q, want %q", sent, wholeDetailRead)
	}
	if ids := detailIDs(t, kea); !slices.Equal(ids, []uint32{1, 2, 3, 4}) {
		t.Errorf("subnet4-get asked for %v, want each listed subnet in order", ids)
	}
}

func TestADetailReadThatEndedLeavesNothingToGoOnWith(t *testing.T) {
	// A read that ends is over: the next read begins at the hash. One that
	// went on from the ended read instead would send nothing and return the
	// subnets read before, so a reconfigured Kea would never be read again.

	// Arrange
	kea := newSubnetKea(t)
	var reader subnetDetailReader
	if _, err := reader.read(t.Context(), newOutcomeRecorder(kea, subnetCommands), ""); err != nil {
		t.Fatalf("the first read: %v", err)
	}
	kea.setHash(t, otherConfigHash)
	sentBefore := len(kea.Calls())

	// Act
	read, err := reader.read(t.Context(), newOutcomeRecorder(kea, subnetCommands), capturedConfigHash)

	// Assert
	if sent := commandsAfter(kea, sentBefore); !slices.Equal(sent, wholeDetailRead) {
		t.Errorf("the next read sent %q, want %q", sent, wholeDetailRead)
	}
	if err != nil || read.state != subnetReadDone || read.hash != otherConfigHash {
		t.Errorf("the next read = state %v, hash %q, %v; want done, %q, nil", read.state, read.hash, err, otherConfigHash)
	}
}

func TestASubnetGoneBeforeItsDetailIsLeftOut(t *testing.T) {
	// A subnet removed between subnet4-list and its subnet4-get is answered
	// as one Kea does not have. That is a configuration change, not a
	// failure: the subnet is left out, the read ends with the others, and
	// subnet4-get is not reported as failed, which would page for a Kea
	// that is serving.

	// Arrange
	kea := newSubnetKea(t)
	kea.answer(2, keatest.Arguments(t, keatest.Subnet4GetMissing321))
	recorder := newOutcomeRecorder(kea, subnetCommands)
	var reader subnetDetailReader

	// Act
	read, err := reader.read(t.Context(), recorder, "")

	// Assert
	if err != nil || read.state != subnetReadDone || !slices.Equal(idsOf(read.subnets), []uint32{1, 3, 4}) {
		t.Errorf("read = state %v, subnets %v, %v; want done with 1, 3, 4, nil", read.state, idsOf(read.subnets), err)
	}
	if outcome := recorder.outcome(cmdSubnet4Get); outcome.kind != succeeded {
		t.Errorf("subnet4-get went %+v, want succeeded", outcome)
	}
}

func TestEachSubnet4GetAsksForOneSubnetByItsIDAlone(t *testing.T) {
	// The fake Kea reads only the ID, so a query that carried anything more
	// or named the subnet another way would pass every other test; this pins
	// the query itself to {"id": N}, the form the captures answer.

	// Arrange
	kea := newSubnetKea(t)
	recorder := newOutcomeRecorder(kea, subnetCommands)
	var reader subnetDetailReader

	// Act
	_, _ = reader.read(t.Context(), recorder, "")

	// Assert
	calls := kea.Calls()
	index := slices.IndexFunc(calls, func(call collecttest.Call) bool { return call.Command == cmdSubnet4Get })
	if index < 0 {
		t.Fatalf("sent %q, want subnet4-get among them", kea.Commands())
	}
	var query map[string]any
	if err := json.Unmarshal(calls[index].Arguments, &query); err != nil || !reflect.DeepEqual(query, map[string]any{"id": float64(1)}) {
		t.Errorf("the first subnet4-get was sent %s (%v), want {\"id\":1}", calls[index].Arguments, err)
	}
}

func TestTheDetailReaderSendsOnlyTheHashCheckWhileTheHashIsTheCachedOne(t *testing.T) {
	// A read with user-context costs one subnet4-get per subnet; while the
	// hash shows the configuration is the one cached, none of that is sent.

	// Arrange
	kea := newSubnetKea(t)
	recorder := newOutcomeRecorder(kea, subnetCommands)
	var reader subnetDetailReader

	// Act
	read, err := reader.read(t.Context(), recorder, capturedConfigHash)

	// Assert
	if err != nil || read.state != subnetReadUnchanged || read.subnets != nil {
		t.Errorf("read = %+v, %v; want unchanged with no subnets, nil", read, err)
	}
	if sent := kea.Commands(); !slices.Equal(sent, []string{cmdConfigHashGet}) {
		t.Errorf("sent %q, want config-hash-get alone", sent)
	}
}

func TestADetailReadCutShortByItsDeadlineGoesOnWhereItStopped(t *testing.T) {
	// A Kea with many subnets cannot answer a subnet4-get each within one
	// round, so a read stops once twice the last call's time no longer fits
	// before ctx's deadline, and the next read goes on at the next subnet,
	// without asking for the hash or the list again; starting over would
	// never finish. With the deadline 750 ms off, the second call, at
	// 250 ms, has exactly the 500 ms that twice the first call's 250 ms
	// needs, and with the deadline a millisecond closer it has a millisecond
	// less.
	tests := []struct {
		name      string
		deadline  time.Duration
		wantFirst []uint32
		wantRest  []uint32
	}{
		{"time for a second call exactly", 750 * time.Millisecond, []uint32{1, 2}, []uint32{3, 4}},
		{"a millisecond short of a second call", 749 * time.Millisecond, []uint32{1}, []uint32{2, 3, 4}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				kea := newSubnetKea(t)
				slowDetails(kea)
				var reader subnetDetailReader
				first, firstErr := reader.read(deadlineAfter(t, testCase.deadline), newOutcomeRecorder(kea, subnetCommands), "")
				firstIDs := detailIDs(t, kea)
				sentBefore := len(kea.Calls())

				// Act
				rest, err := reader.read(t.Context(), newOutcomeRecorder(kea, subnetCommands), "")

				// Assert
				if firstErr != nil || first.state != subnetReadPending || first.subnets != nil || !slices.Equal(firstIDs, testCase.wantFirst) {
					t.Errorf("the first read asked for %v and returned %+v, %v; want %v, pending with nothing, nil",
						firstIDs, first, firstErr, testCase.wantFirst)
				}
				if ids := detailIDs(t, kea)[len(firstIDs):]; !slices.Equal(ids, testCase.wantRest) {
					t.Errorf("the next read asked for %v, want %v", ids, testCase.wantRest)
				}
				if sent := commandsAfter(kea, sentBefore); slices.Contains(sent, cmdConfigHashGet) || slices.Contains(sent, cmdSubnet4List) {
					t.Errorf("the next read sent %q, want subnet4-get alone", sent)
				}
				if err != nil || rest.state != subnetReadDone || rest.hash != capturedConfigHash {
					t.Fatalf("the next read = state %v, hash %q, %v; want done, %q, nil", rest.state, rest.hash, err, capturedConfigHash)
				}
				if views := viewsOf(t, rest.subnets); !reflect.DeepEqual(views, detailedSubnets) {
					t.Errorf("the next read returned %+v, want %+v", views, detailedSubnets)
				}
			})
		})
	}
}

func TestADetailReadReturnsOnceItsNextCallWouldNotEndByItsDeadline(t *testing.T) {
	// A subnet4-get started too close to the round's deadline is cut off by
	// it and fails, taking kea_up down, and leaves the round no time to
	// report. With the deadline 1000 ms off, the calls at 0, 250 and 500 ms
	// fit, the one at 750 ms, with 250 ms to the deadline, does not, so the
	// read returns at 750 ms, before the deadline, with nothing failed, and
	// the next read goes on at subnet 4.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		kea := newSubnetKea(t)
		slowDetails(kea)
		var reader subnetDetailReader
		start := time.Now()
		firstRecorder := newOutcomeRecorder(kea, subnetCommands)
		first, firstErr := reader.read(deadlineAfter(t, 1000*time.Millisecond), firstRecorder, "")
		took := time.Since(start)
		firstIDs := detailIDs(t, kea)

		// Act
		rest, err := reader.read(deadlineAfter(t, 1000*time.Millisecond), newOutcomeRecorder(kea, subnetCommands), "")

		// Assert
		if firstErr != nil || first.state != subnetReadPending || !slices.Equal(firstIDs, []uint32{1, 2, 3}) {
			t.Errorf("the first read asked for %v and returned state %v, %v; want 1, 2, 3, pending, nil", firstIDs, first.state, firstErr)
		}
		if outcome := firstRecorder.outcome(cmdSubnet4Get); outcome.kind != succeeded {
			t.Errorf("subnet4-get went %+v in the first read, want succeeded", outcome)
		}
		if took != 750*time.Millisecond {
			t.Errorf("the first read returned after %v, want 750ms", took)
		}
		if ids := detailIDs(t, kea)[len(firstIDs):]; err != nil || rest.state != subnetReadDone || !slices.Equal(ids, []uint32{4}) {
			t.Errorf("the next read asked for %v and returned state %v, %v; want 4, done, nil", ids, rest.state, err)
		}
	})
}

func TestEachDetailReadStartsItsFirstSubnet4GetWhileItsDeadlineHasNotPassed(t *testing.T) {
	// A read judges each subnet4-get by the last one it timed itself, and
	// the first one by nothing, so it starts while ctx's deadline has not
	// passed. A read that judged its first call by the last read's timing
	// would send nothing in a round left less than twice one call's time,
	// though one call fits, and a slow Kea's read would never end. With the
	// deadline 400 ms off, the read goes on with one subnet4-get, for the
	// subnet the read under way stopped at, though 400 ms is less than twice
	// the 250 ms the last read's calls took; with the deadline passed it
	// sends none and is still pending, not failed. The read under way is
	// cut short after subnet 1 the same way: with 400 ms to its deadline,
	// the second call does not fit.
	tests := []struct {
		name     string
		deadline time.Duration
		wantSent []string
		wantIDs  []uint32
		wantRest []uint32
	}{
		{"a deadline 400 ms ahead", 400 * time.Millisecond, []string{cmdSubnet4Get}, []uint32{2}, []uint32{3, 4}},
		{"a deadline a millisecond passed", -time.Millisecond, []string{}, []uint32{}, []uint32{2, 3, 4}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				kea := newSubnetKea(t)
				slowDetails(kea)
				var reader subnetDetailReader
				underWay, err := reader.read(deadlineAfter(t, 400*time.Millisecond), newOutcomeRecorder(kea, subnetCommands), "")
				if err != nil || underWay.state != subnetReadPending || !slices.Equal(detailIDs(t, kea), []uint32{1}) {
					t.Fatalf("the read put under way asked for %v and returned state %v, %v; want 1, pending, nil",
						detailIDs(t, kea), underWay.state, err)
				}
				sentBefore := len(kea.Calls())
				ctx := deadlineAfter(t, testCase.deadline)

				// Act
				read, err := reader.read(ctx, newOutcomeRecorder(kea, subnetCommands), "")
				sent, askedInRead := commandsAfter(kea, sentBefore), detailIDs(t, kea)[1:]
				rest, restErr := reader.read(t.Context(), newOutcomeRecorder(kea, subnetCommands), "")

				// Assert
				if !slices.Equal(sent, testCase.wantSent) || !slices.Equal(askedInRead, testCase.wantIDs) {
					t.Errorf("the read sent %q asking for %v, want %q asking for %v", sent, askedInRead, testCase.wantSent, testCase.wantIDs)
				}
				if err != nil || read.state != subnetReadPending || read.subnets != nil {
					t.Errorf("the read returned %+v, %v; want pending with nothing, nil", read, err)
				}
				if ids := detailIDs(t, kea)[1+len(askedInRead):]; restErr != nil || rest.state != subnetReadDone || !slices.Equal(ids, testCase.wantRest) {
					t.Errorf("the next read asked for %v and returned state %v, %v; want %v, done, nil", ids, rest.state, restErr, testCase.wantRest)
				}
			})
		})
	}
}

func TestADetailReadAFailedSubnet4GetStoppedGoesOnAtThatSubnet(t *testing.T) {
	// A read a failed subnet4-get stopped is not over: the next read goes on
	// at the subnet that failed, on the configuration the read began on,
	// without the hash or the list; starting over would ask again for every
	// subnet already read, and a Kea with many subnets that fails now and
	// then would never finish. A later hash shows any change since.
	refusal := errors.New("refused")
	tests := []struct {
		name    string
		edit    func(arguments map[string]any)
		refused error
		want    error
	}{
		{"refused", unedited, refusal, refusal},
		{"a reply that cannot be read", dropFromFirstSubnet("id", "subnet4"), nil, errSubnetWithoutIdentity},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			kea.answer(2, keatest.DerivedArguments(t, keatest.Subnet4GetNoContext321, testCase.edit))
			kea.refuse(2, testCase.refused)
			var reader subnetDetailReader
			recorder := newOutcomeRecorder(kea, subnetCommands)
			failed, failure := reader.read(t.Context(), recorder, "")
			kea.answer(2, keatest.Arguments(t, keatest.Subnet4GetNoContext321))
			kea.refuse(2, nil)
			kea.setHash(t, otherConfigHash)
			sentBefore := len(kea.Calls())
			askedBefore := len(detailIDs(t, kea))

			// Act
			read, err := reader.read(t.Context(), newOutcomeRecorder(kea, subnetCommands), "")

			// Assert
			if !errors.Is(failure, testCase.want) || failed.state != 0 || failed.subnets != nil {
				t.Errorf("the failed read = %+v, %v; want nothing, %v", failed, failure, testCase.want)
			}
			if outcome := recorder.outcome(cmdSubnet4Get); !outcome.metricsMissing() || !errors.Is(outcome.err, testCase.want) {
				t.Errorf("subnet4-get went %+v, want failed with %v", outcome, testCase.want)
			}
			want := []string{cmdSubnet4Get, cmdSubnet4Get, cmdSubnet4Get}
			if sent := commandsAfter(kea, sentBefore); !slices.Equal(sent, want) {
				t.Errorf("the next read sent %q, want %q", sent, want)
			}
			if ids := detailIDs(t, kea)[askedBefore:]; !slices.Equal(ids, []uint32{2, 3, 4}) {
				t.Errorf("the next read asked for %v, want 2, 3, 4", ids)
			}
			if err != nil || read.state != subnetReadDone || read.hash != capturedConfigHash {
				t.Fatalf("the next read = state %v, hash %q, %v; want done, %q, nil", read.state, read.hash, err, capturedConfigHash)
			}
			if views := viewsOf(t, read.subnets); !reflect.DeepEqual(views, detailedSubnets) {
				t.Errorf("the next read returned %+v, want %+v", views, detailedSubnets)
			}
		})
	}
}

func TestADetailReadThatFailsEndsWithItsFailureRecorded(t *testing.T) {
	// Whichever of its commands fails, the read ends with that failure and
	// the round sees it on that command: kea_command_up names it, and the
	// cached identity, if any, is reported as stale.
	refusal := errors.New("refused")
	tests := []struct {
		name    string
		command string
		capture string
		edit    func(arguments map[string]any)
		refused error
		want    error
	}{
		{"config-hash-get refused", cmdConfigHashGet, keatest.ConfigHashGet321, unedited, refusal, refusal},
		{"config-hash-get without a hash", cmdConfigHashGet, keatest.ConfigHashGet321,
			func(arguments map[string]any) { delete(arguments, "hash") }, nil, errNoConfigHash},
		{"subnet4-list refused", cmdSubnet4List, keatest.Subnet4List321, unedited, refusal, refusal},
		{"subnet4-list without an ID", cmdSubnet4List, keatest.Subnet4List321, dropFromFirstSubnet("id", "subnets"), nil,
			errSubnetWithoutIdentity},
		{"subnet4-get refused", cmdSubnet4Get, keatest.Subnet4Get321, unedited, refusal, refusal},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			kea.Replies[testCase.command] = keatest.DerivedArguments(t, testCase.capture, testCase.edit)
			kea.Errs = map[string]error{testCase.command: testCase.refused}
			recorder := newOutcomeRecorder(kea, subnetCommands)
			var reader subnetDetailReader

			// Act
			read, err := reader.read(t.Context(), recorder, "")

			// Assert
			if !errors.Is(err, testCase.want) || read.state != 0 || read.subnets != nil {
				t.Errorf("read = %+v, %v; want nothing, %v", read, err, testCase.want)
			}
			if outcome := recorder.outcome(testCase.command); !outcome.metricsMissing() || !errors.Is(outcome.err, testCase.want) {
				t.Errorf("%s went %+v, want failed with %v", testCase.command, outcome, testCase.want)
			}
		})
	}
}
