package keatest

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/tbtest"
)

// Tests for captures.go: reading the captures, and the captures themselves.

func TestArgumentsAreThoseOfTheFirstReply(t *testing.T) {
	// A Kea client returns the arguments of the first reply, so a capture
	// stands in for Kea only once it is read the same way.

	// Arrange
	const name = StatusGet

	// Act
	arguments := Arguments(t, name)

	// Assert
	var status struct {
		HighAvailability []json.RawMessage `json:"high-availability"`
	}
	if err := json.Unmarshal(arguments, &status); err != nil || len(status.HighAvailability) == 0 {
		t.Errorf("arguments of %s = %s, want the status-get arguments with its HA relationship", name, arguments)
	}
}

func TestAMissingCaptureFailsTheTest(t *testing.T) {
	// A misspelt capture name must fail the test that asked for it, at every
	// helper that reads one, rather than hand it no data to pass on.
	helpers := map[string]func(testing.TB){
		"Reply":       func(tb testing.TB) { Reply(tb, "no-such-capture.json") },
		"Arguments":   func(tb testing.TB) { Arguments(tb, "no-such-capture.json") },
		"Statistics":  func(tb testing.TB) { Statistics[json.RawMessage](tb, "no-such-capture.json") },
		"NewestValue": func(tb testing.TB) { NewestValue(tb, "no-such-capture.json", "pkt4-sent") },
	}
	for name, read := range helpers {
		t.Run(name, func(t *testing.T) {
			// Arrange
			recorder := &tbtest.Recording{TB: t}

			// Act
			read(recorder)

			// Assert
			if len(recorder.Failures) == 0 {
				t.Error("reading a missing capture did not fail the test")
			}
		})
	}
}

func TestFirstArgumentsRefusesAReplyWithNoneToGive(t *testing.T) {
	// Kea answers with an array of replies; neither an empty array nor
	// something other than an array holds arguments to read.
	for name, reply := range map[string]string{"empty array": `[]`, "not an array": `{}`} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			body := []byte(reply)

			// Act
			_, err := firstArguments(body)

			// Assert
			if err == nil {
				t.Errorf("firstArguments(%s) succeeded, want an error", reply)
			}
		})
	}
}

func TestDropReasonsPartitionTheDropTotalOnEveryCapture(t *testing.T) {
	// The drop reasons sum to the total on every capture, including a
	// hot-standby standby that drops every packet. Between packets received
	// and the typed counters, the only relation asserted is that the typed
	// counters never exceed packets received (docs/explanation/metrics.md,
	// "Drop reasons and the drop total").
	for _, name := range []string{
		StatisticGetAll, StatisticGetAllWithFailures321, StatisticGetAllStandby,
		StatisticGetAllPoolsReconfigured321, StatisticGetAllPoolsAfterSubnet4Add321,
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			reasons := []string{
				"pkt4-queue-full", "pkt4-parse-failed", "pkt4-processing-failed",
				"pkt4-service-disabled", "pkt4-admin-filtered", "pkt4-limit-exceeded",
				"pkt4-rfc-violation", "pkt4-not-for-us", "pkt4-duplicate",
			}
			statistics := Statistics[json.RawMessage](t, name)
			dropTotal := newestValue(t, statistics, name, "pkt4-receive-drop")
			received := newestValue(t, statistics, name, "pkt4-received")

			// Act
			var summed float64
			for _, reason := range reasons {
				summed += newestValue(t, statistics, name, reason)
			}
			var typed float64
			for key := range statistics {
				if key != "pkt4-received" && strings.HasPrefix(key, "pkt4-") && strings.HasSuffix(key, "-received") {
					typed += newestValue(t, statistics, name, key)
				}
			}

			// Assert
			if summed != dropTotal {
				t.Errorf("drop reasons sum to %v, pkt4-receive-drop is %v; they must agree", summed, dropTotal)
			}
			if typed > received {
				t.Errorf("typed counters sum to %v but only %v packets were received", typed, received)
			}
		})
	}
}

func TestTheFailuresCaptureCarriesAFailureUnderEveryKey(t *testing.T) {
	// The failures capture exists for the subnet[N].v4-allocation-fail* keys,
	// which a healthy capture lacks (docs/explanation/metrics.md,
	// "Per-subnet allocation failures start at 0"), each scope and cause
	// in some subnet. This package guarantees the content of its captures,
	// so a test that relies on these keys fails here, naming the capture,
	// rather than far away in what the exporter makes of it.

	// Arrange
	newest := NewestValues(t, StatisticGetAllWithFailures321)

	// Act
	counted := map[string]float64{}
	for _, failure := range AllocationFailures() {
		for _, value := range SubnetValues(newest, failure) {
			counted[failure] += value
		}
	}

	// Assert
	for _, failure := range AllocationFailures() {
		if counted[failure] <= 0 {
			t.Errorf("capture counts no failure under subnet[N].%s; without one it covers nothing the real capture does not", failure)
		}
	}
}

// poolLayout is what a statistic-get-all capture says of its subnets' pools:
// by subnet ID, how many times over its pools' total-addresses count its
// own, the pool-ids that have a total-addresses, and the pool-ids that have
// assigned-addresses and no total-addresses.
type poolLayout struct {
	multiples  map[int]float64
	poolIDs    map[int][]int
	noCapacity map[int][]int
}

// readPoolLayout reads the poolLayout of the statistic-get-all capture
// called name, from the pools of every subnet it holds pool statistics of.
func readPoolLayout(t *testing.T, name string) poolLayout {
	t.Helper()
	newest := NewestValues(t, name)
	layout := poolLayout{multiples: CapacityMultiples(t, newest), poolIDs: map[int][]int{}, noCapacity: map[int][]int{}}
	for pool, statistics := range PoolStatistics(newest) {
		_, hasCapacity := statistics[TotalAddresses]
		_, hasAssigned := statistics[AssignedAddresses]
		switch {
		case hasCapacity:
			layout.poolIDs[pool.SubnetID] = append(layout.poolIDs[pool.SubnetID], pool.PoolID)
		case hasAssigned:
			layout.noCapacity[pool.SubnetID] = append(layout.noCapacity[pool.SubnetID], pool.PoolID)
		}
	}
	for _, poolIDs := range layout.poolIDs {
		slices.Sort(poolIDs)
	}
	for _, poolIDs := range layout.noCapacity {
		slices.Sort(poolIDs)
	}
	return layout
}

func TestThePoolCapturesHoldThePoolsTheirNamesSay(t *testing.T) {
	// The per-pool captures exist for what Kea does to pool statistics that a
	// production capture does not show (docs/explanation/project.md,
	// "Compatibility is checked against a real Kea"): pool-ids apart from
	// 0, a pool-id with assigned addresses and no capacity, and capacities
	// counted again by subnet4-add. This package guarantees the content of
	// its captures, so a test that relies on it fails here, naming the
	// capture, rather than far away in what the exporter makes of it.
	tests := []struct {
		name    string
		capture string
		want    poolLayout
	}{
		{
			name:    "after a full reconfiguration, every subnet's pools add up to its own",
			capture: StatisticGetAllPoolsReconfigured321,
			want: poolLayout{
				multiples:  map[int]float64{1: 1, 2: 1, 3: 1, 4: 1, 6: 1},
				poolIDs:    map[int][]int{1: {0}, 2: {7, 9}, 3: {0}, 4: {0}, 6: {0}},
				noCapacity: map[int][]int{2: {0}},
			},
		},
		{
			name:    "after a subnet4-add, the subnets it found count their pools twice",
			capture: StatisticGetAllPoolsAfterSubnet4Add321,
			want: poolLayout{
				multiples:  map[int]float64{1: 2, 2: 2, 3: 1},
				poolIDs:    map[int][]int{1: {0}, 2: {7, 9}, 3: {0}},
				noCapacity: map[int][]int{2: {0}},
			},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange: the capture testCase names.

			// Act
			got := readPoolLayout(t, testCase.capture)

			// Assert
			if !reflect.DeepEqual(got, testCase.want) {
				t.Errorf("%s holds the pools %+v, want %+v", testCase.capture, got, testCase.want)
			}
		})
	}
}

func TestLeasePageCapturesHoldWhatTheyCountAndOnlyAnEmptyOneIsResultThree(t *testing.T) {
	// A page says how many leases it holds. A page with leases answers
	// result 0; the page after the last lease answers result 3, Kea's
	// "empty", with none. A retaken capture that broke this would no longer
	// be the case its name says.
	tests := []struct {
		name       string
		wantResult int
	}{
		{name: Lease4GetPage321, wantResult: 0},
		{name: Lease4GetPageLast321, wantResult: 0},
		{name: Lease4GetPageEmpty321, wantResult: 3},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			var replies []struct {
				Result    int `json:"result"`
				Arguments struct {
					Count  int               `json:"count"`
					Leases []json.RawMessage `json:"leases"`
				} `json:"arguments"`
			}

			// Act
			err := json.Unmarshal(Reply(t, testCase.name), &replies)

			// Assert
			if err != nil || len(replies) != 1 {
				t.Fatalf("decode %s: %v, %d replies; want one", testCase.name, err, len(replies))
			}
			page := replies[0]
			if page.Result != testCase.wantResult {
				t.Errorf("%s answers result %d, want %d", testCase.name, page.Result, testCase.wantResult)
			}
			if page.Arguments.Count != len(page.Arguments.Leases) {
				t.Errorf("%s counts %d leases but holds %d", testCase.name, page.Arguments.Count, len(page.Arguments.Leases))
			}
			if empty := len(page.Arguments.Leases) == 0; empty != (page.Result == 3) {
				t.Errorf("%s holds %d leases and answers result %d; want no leases exactly when the result is 3",
					testCase.name, len(page.Arguments.Leases), page.Result)
			}
		})
	}
}

// replyShape is the result code of the one reply in the capture called name,
// and whether that reply carries arguments; a capture of other than one
// reply fails t.
func replyShape(t *testing.T, name string) (result int, hasArguments bool) {
	t.Helper()
	var replies []struct {
		Result    int             `json:"result"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(Reply(t, name), &replies); err != nil || len(replies) != 1 {
		t.Fatalf("decode %s: %v, %d replies; want one", name, err, len(replies))
	}
	return replies[0].Result, len(replies[0].Arguments) > 0
}

func TestEachSubnetAndConfigCaptureIsTheAnswerItsNameSays(t *testing.T) {
	// A capture stands for one of Kea's answers: a success with arguments,
	// Kea's "empty" with none for a subnet that does not exist, or "not
	// supported" with none for a command whose hook is not loaded. A
	// retaken capture that changed that would no longer be the case its
	// name says.
	tests := []struct {
		name          string
		wantResult    int
		wantArguments bool
	}{
		{ListCommands321, 0, true},
		{ListCommandsNoSubnetCmds321, 0, true},
		{Subnet4List321, 0, true},
		{Subnet4Get321, 0, true},
		{Subnet4GetNoContext321, 0, true},
		{Subnet4GetInNetwork321, 0, true},
		{Subnet4GetMissing321, 3, false},
		{Subnet4ListUnsupported321, 2, false},
		{ConfigHashGet321, 0, true},
		{ConfigGet321, 0, true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			name := testCase.name

			// Act
			result, hasArguments := replyShape(t, name)

			// Assert
			if result != testCase.wantResult || hasArguments != testCase.wantArguments {
				t.Errorf("%s answers result %d, with arguments %v; want %d, %v",
					name, result, hasArguments, testCase.wantResult, testCase.wantArguments)
			}
		})
	}
}

func TestOnlyTheHookedListCommandsCaptureListsTheSubnetCommands(t *testing.T) {
	// The two list-commands captures stand for a Kea with the subnet_cmds
	// hook and one without; each lists config-get, which Kea always has.
	tests := []struct {
		name       string
		wantSubnet bool
	}{
		{ListCommands321, true},
		{ListCommandsNoSubnetCmds321, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			var commands []string

			// Act
			err := json.Unmarshal(Arguments(t, testCase.name), &commands)

			// Assert
			if err != nil {
				t.Fatalf("decode %s: %v", testCase.name, err)
			}
			list, get, config := slices.Contains(commands, "subnet4-list"), slices.Contains(commands, "subnet4-get"),
				slices.Contains(commands, "config-get")
			if list != testCase.wantSubnet || get != testCase.wantSubnet || !config {
				t.Errorf("%s lists subnet4-list %v, subnet4-get %v, config-get %v; want %v, %v, true", testCase.name,
					list, get, config, testCase.wantSubnet, testCase.wantSubnet)
			}
		})
	}
}

func TestTheConfigCapturesCarryOneHash(t *testing.T) {
	// config-get carries the hash of the configuration it returns, the one
	// config-hash-get returns for it; the captures come from one Kea, so a
	// reader of both can be tested against the pair.

	// Arrange
	var hashed, config struct {
		Hash string `json:"hash"`
	}

	// Act
	hashErr := json.Unmarshal(Arguments(t, ConfigHashGet321), &hashed)
	configErr := json.Unmarshal(Arguments(t, ConfigGet321), &config)

	// Assert
	if hashErr != nil || configErr != nil || hashed.Hash == "" || hashed.Hash != config.Hash {
		t.Errorf("config-hash-get's hash %q (%v), config-get's %q (%v); want the same, not empty",
			hashed.Hash, hashErr, config.Hash, configErr)
	}
}
