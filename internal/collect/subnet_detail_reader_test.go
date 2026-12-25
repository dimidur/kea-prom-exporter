package collect

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for subnet_detail_reader.go: a read of subnet identity with
// user-context begun at the hash and the list, left pending with its
// subnet4-get calls, each call sent with sendNext, gone on with until those
// are done, and dropped by the reader then. sendCalls sends the calls one at
// a time, as a round does.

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

// beginDetailRead is what a detail read sends to begin, once the hash is
// not the cached one.
var beginDetailRead = []string{cmdConfigHashGet, cmdSubnet4List}

// commandsAfter returns the commands kea received after its first sent.
func commandsAfter(kea *subnetKea, sent int) []string { return kea.Commands()[sent:] }

// noSubnetListed edits a subnet4-list reply to list no subnet, as Kea
// answers with none configured.
func noSubnetListed(arguments map[string]any) { arguments["subnets"] = []any{} }

func TestTheDetailReaderBeginsAtTheHashAndTheListAndLeavesEachSubnetsDetailToItsCalls(t *testing.T) {
	// A read with user-context costs a subnet4-get per subnet, too many for
	// one round on a Kea with many subnets, so the reader sends only the
	// hash and the list and hands the round the rest as the read's calls. A
	// reader that sent subnet4-get itself would hold the round until its
	// subnets were done, starving the lease pages; calls that missed a
	// listed subnet, or the hash the read began on, would cache the wrong
	// identity. subnet4-get alone carries a subnet's user-context and only
	// subnet4-list its shared network, so each subnet joins the two.

	// Arrange
	kea := newSubnetKea(t)
	recorder := newOutcomeRecorder(kea, subnetCommands)
	var reader subnetDetailReader

	// Act: the read, then its calls sent as a round sends them.
	read, err := reader.read(t.Context(), recorder, "")
	sentByRead := kea.Commands()
	whole, wholeErr := sendCalls(t.Context(), recorder, read, len(detailedSubnets))

	// Assert
	if !slices.Equal(sentByRead, beginDetailRead) {
		t.Errorf("the read sent %q, want %q", sentByRead, beginDetailRead)
	}
	if err != nil || read.state != subnetReadPending || read.subnets != nil || read.calls == nil {
		t.Errorf("read = state %v, subnets %v, calls %v, %v; want pending with calls and nothing found, nil",
			read.state, read.subnets, read.calls, err)
	}
	if wholeErr != nil || whole.state != subnetReadDone || whole.hash != capturedConfigHash || whole.calls != nil {
		t.Fatalf("the calls sent = state %v, hash %q, calls %+v, %v; want done, %q, no calls, nil",
			whole.state, whole.hash, whole.calls, wholeErr, capturedConfigHash)
	}
	if views := viewsOf(t, whole.subnets); !reflect.DeepEqual(views, detailedSubnets) {
		t.Errorf("the calls read %+v, want %+v", views, detailedSubnets)
	}
}

func TestEachCallOfADetailReadSendsOneSubnet4GetForTheNextListedSubnet(t *testing.T) {
	// The round shares its time between its reads call by call, so each
	// call sends exactly one subnet4-get, for the next listed subnet in
	// order, and returns the read pending while another is left and done
	// after the last. A call that sent more would take its time from the
	// lease pages; one that skipped a subnet would leave its user-context
	// out; one still pending after the last would spend a turn of the round
	// for nothing and never be cached.

	// Arrange
	kea := newSubnetKea(t)
	recorder := newOutcomeRecorder(kea, subnetCommands)
	var reader subnetDetailReader
	read, err := reader.read(t.Context(), recorder, "")
	if err != nil {
		t.Fatalf("the read: %v", err)
	}
	type call struct {
		asked []uint32
		state subnetReadState
	}
	var calls []call

	// Act: one call more than the subnets listed at most.
	for read.calls != nil && len(calls) <= len(detailedSubnets) {
		askedBefore := len(detailIDs(t, kea))
		read, err = read.calls.sendNext(t.Context(), recorder)
		if err != nil {
			t.Fatalf("call %d: %v", len(calls)+1, err)
		}
		calls = append(calls, call{asked: detailIDs(t, kea)[askedBefore:], state: read.state})
	}

	// Assert
	want := []call{
		{[]uint32{1}, subnetReadPending}, {[]uint32{2}, subnetReadPending},
		{[]uint32{3}, subnetReadPending}, {[]uint32{4}, subnetReadDone},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("the calls asked for and left the read %+v, want %+v", calls, want)
	}
}

func TestEachSubnet4GetAsksForOneSubnetByItsIDAlone(t *testing.T) {
	// The fake Kea reads only the ID, so a query that carried anything more
	// or named the subnet another way would pass every other test; this pins
	// each query itself to {"id": N}, the form the captures answer.

	// Arrange
	kea := newSubnetKea(t)
	recorder := newOutcomeRecorder(kea, subnetCommands)
	var reader subnetDetailReader
	read, err := reader.read(t.Context(), recorder, "")
	if err != nil {
		t.Fatalf("the read: %v", err)
	}

	// Act
	_, err = sendCalls(t.Context(), recorder, read, len(detailedSubnets))

	// Assert
	var queries []map[string]any
	for _, sent := range kea.Calls() {
		if sent.Command != cmdSubnet4Get {
			continue
		}
		queries = append(queries, decodedQuery(t, sent))
	}
	want := []map[string]any{{"id": float64(1)}, {"id": float64(2)}, {"id": float64(3)}, {"id": float64(4)}}
	if err != nil || !reflect.DeepEqual(queries, want) {
		t.Errorf("the calls sent subnet4-get with %v, %v; want %v, nil", queries, err, want)
	}
}

// decodedQuery returns the arguments sent carried, decoded, failing the test
// if they cannot be.
func decodedQuery(t *testing.T, sent collecttest.Call) map[string]any {
	t.Helper()
	var query map[string]any
	if err := json.Unmarshal(sent.Arguments, &query); err != nil {
		t.Fatalf("decode the arguments %s of %s: %v", sent.Arguments, sent.Command, err)
	}
	return query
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
	read, err := reader.read(t.Context(), recorder, "")
	if err != nil {
		t.Fatalf("the read: %v", err)
	}

	// Act
	whole, err := sendCalls(t.Context(), recorder, read, len(detailedSubnets))

	// Assert
	if err != nil || whole.state != subnetReadDone || !slices.Equal(idsOf(whole.subnets), []uint32{1, 3, 4}) {
		t.Errorf("the calls read state %v, subnets %v, %v; want done with 1, 3, 4, nil", whole.state, idsOf(whole.subnets), err)
	}
	if outcome := recorder.outcome(cmdSubnet4Get); outcome.kind != succeeded {
		t.Errorf("subnet4-get went %+v, want succeeded", outcome)
	}
}

func TestADetailReadAFailedSubnet4GetStoppedGoesOnAtThatSubnet(t *testing.T) {
	// A failed subnet4-get stops the read at that subnet with its failure,
	// recorded on subnet4-get, and the next read goes on there, on the
	// configuration it began on, without the hash or the list: starting
	// over would ask again for every subnet already read, and a Kea with
	// many subnets that fails now and then would never finish; moving past
	// the subnet would read the identity without it. A later hash shows any
	// change since.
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
			begun, err := reader.read(t.Context(), recorder, "")
			if err != nil {
				t.Fatalf("the read: %v", err)
			}
			failed, failure := sendCalls(t.Context(), recorder, begun, len(detailedSubnets))
			askedBefore := len(detailIDs(t, kea))
			kea.answer(2, keatest.Arguments(t, keatest.Subnet4GetNoContext321))
			kea.refuse(2, nil)
			kea.setHash(t, otherConfigHash)
			sentBefore := len(kea.Calls())

			// Act: the next read, then its calls, through that round's own
			// recorder.
			nextRecorder := newOutcomeRecorder(kea, subnetCommands)
			next, err := reader.read(t.Context(), nextRecorder, "")
			sentByRead := commandsAfter(kea, sentBefore)
			whole, wholeErr := sendCalls(t.Context(), nextRecorder, next, len(detailedSubnets))

			// Assert
			if ids := detailIDs(t, kea)[:askedBefore]; !errors.Is(failure, testCase.want) || failed.state != 0 || failed.calls != nil ||
				!slices.Equal(ids, []uint32{1, 2}) {
				t.Errorf("the failed calls asked for %v and left %+v, %v; want 1, 2, nothing, %v", ids, failed, failure, testCase.want)
			}
			if outcome := recorder.outcome(cmdSubnet4Get); !outcome.metricsMissing() || !errors.Is(outcome.err, testCase.want) {
				t.Errorf("subnet4-get went %+v, want failed with %v", outcome, testCase.want)
			}
			if err != nil || len(sentByRead) != 0 || next.state != subnetReadPending {
				t.Errorf("the next read sent %q and read state %v, %v; want nothing, pending, nil", sentByRead, next.state, err)
			}
			if ids := detailIDs(t, kea)[askedBefore:]; !slices.Equal(ids, []uint32{2, 3, 4}) {
				t.Errorf("the next read's calls asked for %v, want 2, 3, 4", ids)
			}
			if wholeErr != nil || whole.state != subnetReadDone || whole.hash != capturedConfigHash {
				t.Fatalf("the next read's calls read state %v, hash %q, %v; want done, the hash it began on, %q, nil",
					whole.state, whole.hash, wholeErr, capturedConfigHash)
			}
			if views := viewsOf(t, whole.subnets); !reflect.DeepEqual(views, detailedSubnets) {
				t.Errorf("the next read's calls read %+v, want %+v", views, detailedSubnets)
			}
		})
	}
}

func TestADetailReadUnderWayGoesOnWithItsCallsWithoutTheHashOrTheList(t *testing.T) {
	// A read whose calls a round left unfinished goes on where it stopped,
	// on the configuration it began on, and asks Kea nothing to do so:
	// asking the hash or the list again would start over, and a read too
	// big for one round would never end. A later hash shows any change
	// since.

	// Arrange
	kea := newSubnetKea(t)
	var reader subnetDetailReader
	recorder := newOutcomeRecorder(kea, subnetCommands)
	underWay, err := reader.read(t.Context(), recorder, "")
	if err != nil {
		t.Fatalf("the read put under way: %v", err)
	}
	if _, err := sendCalls(t.Context(), recorder, underWay, 2); err != nil {
		t.Fatalf("the round that sent two of its calls: %v", err)
	}
	kea.setHash(t, otherConfigHash)
	sentBefore := len(kea.Calls())

	// Act: the read going on, then the calls it has left, through that
	// round's own recorder.
	nextRecorder := newOutcomeRecorder(kea, subnetCommands)
	read, err := reader.read(t.Context(), nextRecorder, "")
	sentByRead := commandsAfter(kea, sentBefore)
	rest, restErr := sendCalls(t.Context(), nextRecorder, read, len(detailedSubnets))

	// Assert
	if len(sentByRead) != 0 {
		t.Errorf("the read going on sent %q, want nothing", sentByRead)
	}
	if err != nil || read.state != subnetReadPending || read.calls == nil {
		t.Errorf("the read going on = state %v, calls %+v, %v; want pending with calls, nil", read.state, read.calls, err)
	}
	if ids := detailIDs(t, kea)[2:]; restErr != nil || !slices.Equal(ids, []uint32{3, 4}) || rest.hash != capturedConfigHash {
		t.Errorf("the rest asked for %v and read hash %q, %v; want 3, 4, the hash it began on, %q, nil",
			ids, rest.hash, restErr, capturedConfigHash)
	}
}

func TestADetailReadThatEndedLeavesNothingToGoOnWith(t *testing.T) {
	// A read whose calls are done is over: the next read begins at the hash.
	// One that went on from the ended read instead would send nothing and
	// return the subnets read before, so a reconfigured Kea would never be
	// read again.

	// Arrange
	kea := newSubnetKea(t)
	var reader subnetDetailReader
	recorder := newOutcomeRecorder(kea, subnetCommands)
	first, err := reader.read(t.Context(), recorder, "")
	if err != nil {
		t.Fatalf("the first read: %v", err)
	}
	if ended, err := sendCalls(t.Context(), recorder, first, len(detailedSubnets)); err != nil || ended.state != subnetReadDone {
		t.Fatalf("the first read's calls = state %v, %v; want done, nil", ended.state, err)
	}
	kea.setHash(t, otherConfigHash)
	sentBefore := len(kea.Calls())

	// Act: the next read, then its calls, through that round's own recorder.
	nextRecorder := newOutcomeRecorder(kea, subnetCommands)
	read, err := reader.read(t.Context(), nextRecorder, capturedConfigHash)
	sentByRead := commandsAfter(kea, sentBefore)
	whole, wholeErr := sendCalls(t.Context(), nextRecorder, read, len(detailedSubnets))

	// Assert
	if !slices.Equal(sentByRead, beginDetailRead) {
		t.Errorf("the next read sent %q, want %q", sentByRead, beginDetailRead)
	}
	if err != nil || read.state != subnetReadPending || read.calls == nil {
		t.Errorf("the next read = state %v, calls %+v, %v; want pending with calls, nil", read.state, read.calls, err)
	}
	if ids := detailIDs(t, kea)[len(detailedSubnets):]; wholeErr != nil || whole.state != subnetReadDone ||
		whole.hash != otherConfigHash || !slices.Equal(ids, []uint32{1, 2, 3, 4}) {
		t.Errorf("the next read's calls asked for %v and read state %v, hash %q, %v; want 1 to 4, done, %q, nil",
			ids, whole.state, whole.hash, wholeErr, otherConfigHash)
	}
}

func TestADetailReadOfAKeaWithNoSubnetIsDone(t *testing.T) {
	// A Kea with no subnet yet lists none, which leaves no subnet4-get to
	// send: the read is done with no subnets and the hash. Left pending, it
	// would make every round a refresh due at once, each sending
	// config-hash-get, which serialises Kea's whole configuration, and
	// nothing would ever be cached. The reply with no subnet is derived from
	// the capture.

	// Arrange
	kea := newSubnetKea(t)
	kea.Replies[cmdSubnet4List] = keatest.DerivedArguments(t, keatest.Subnet4List321, noSubnetListed)
	var reader subnetDetailReader

	// Act
	read, err := reader.read(t.Context(), newOutcomeRecorder(kea, subnetCommands), "")

	// Assert
	if err != nil || read.state != subnetReadDone || len(read.subnets) != 0 || read.hash != capturedConfigHash || read.calls != nil {
		t.Errorf("read = state %v, subnets %v, hash %q, calls %+v, %v; want done with none, %q, no calls, nil",
			read.state, read.subnets, read.hash, read.calls, err, capturedConfigHash)
	}
	if sent := kea.Commands(); !slices.Equal(sent, beginDetailRead) {
		t.Errorf("sent %q, want %q", sent, beginDetailRead)
	}
}

func TestAFinishedDetailReadLeavesTheReaderHoldingNoSubnet(t *testing.T) {
	// The reader lives as long as the exporter, so a read it kept once done
	// would hold every listed subnet and every one found beside the cache
	// until the next read began, a copy of the whole configuration's
	// identity for an interval at a time. Once a read is done, whether its
	// last call was sent or Kea listed no subnet, the reader holds none of
	// it; a read with a call left is still held, to go on from.
	tests := []struct {
		name     string
		edit     func(arguments map[string]any)
		sent     int
		wantHeld bool
	}{
		{"every call sent", unedited, 4, false},
		{"no subnet listed", noSubnetListed, 0, false},
		{"a call left", unedited, 3, true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			kea.Replies[cmdSubnet4List] = keatest.DerivedArguments(t, keatest.Subnet4List321, testCase.edit)
			recorder := newOutcomeRecorder(kea, subnetCommands)
			var reader subnetDetailReader

			// Act
			read, err := reader.read(t.Context(), recorder, "")
			if err == nil {
				read, err = sendCalls(t.Context(), recorder, read, testCase.sent)
			}

			// Assert
			if held := reader.cursor != nil; err != nil || held != testCase.wantHeld {
				t.Errorf("the reader holds a read %v after state %v, %v; want %v, nil", held, read.state, err, testCase.wantHeld)
			}
		})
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
	if err != nil || read.state != subnetReadUnchanged || read.subnets != nil || read.calls != nil {
		t.Errorf("read = %+v, %v; want unchanged with no subnets and no calls, nil", read, err)
	}
	if sent := kea.Commands(); !slices.Equal(sent, []string{cmdConfigHashGet}) {
		t.Errorf("sent %q, want config-hash-get alone", sent)
	}
}

func TestADetailReadThatFailsEndsWithItsFailureRecorded(t *testing.T) {
	// Whichever command a read sends to begin fails, the read ends with
	// that failure and the round sees it on that command: kea_command_up
	// names it, and the cached identity, if any, is reported as stale.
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
			if !errors.Is(err, testCase.want) || read.state != 0 || read.subnets != nil || read.calls != nil {
				t.Errorf("read = %+v, %v; want nothing, %v", read, err, testCase.want)
			}
			if outcome := recorder.outcome(testCase.command); !outcome.metricsMissing() || !errors.Is(outcome.err, testCase.want) {
				t.Errorf("%s went %+v, want failed with %v", testCase.command, outcome, testCase.want)
			}
		})
	}
}
