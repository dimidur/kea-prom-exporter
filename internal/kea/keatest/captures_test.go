package keatest

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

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
		"Reply":      func(tb testing.TB) { Reply(tb, "no-such-capture.json") },
		"Arguments":  func(tb testing.TB) { Arguments(tb, "no-such-capture.json") },
		"Statistics": func(tb testing.TB) { Statistics[json.RawMessage](tb, "no-such-capture.json") },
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

func TestCapturesKeepKeasSampleShape(t *testing.T) {
	// Kea records one sample per increment, capped at 20, newest first. The
	// derived capture was hand-checked against that rule once; this keeps it
	// true through the next edit, which is the point at which a capture
	// quietly stops resembling the daemon.
	for _, name := range []string{StatisticGetAll, StatisticGetAllWithFailures} {
		t.Run(name, func(t *testing.T) {
			// Arrange: the exceptions are gauges, inherited unmodified from
			// the real capture, where they also break the rule; then the
			// capture's samples.
			gauges := map[string]bool{
				"subnet[1].pool[0].assigned-addresses": true,
				"subnet[1].pool[0].total-addresses":    true,
				"subnet[1].total-addresses":            true,
				"declined-addresses":                   true,
			}
			samplesFor := func(value int) int { return min(value+1, 20) }
			statistics := Statistics[[][]json.RawMessage](t, name)

			// Act + Assert
			for key, samples := range statistics {
				if len(samples) == 0 {
					t.Errorf("%s: no samples", key)
					continue
				}
				var previous time.Time
				for i, sample := range samples {
					var stamp string
					if err := json.Unmarshal(sample[1], &stamp); err != nil {
						t.Errorf("%s sample %d: timestamp is not a string: %v", key, i, err)
						continue
					}
					at, err := time.Parse("2006-01-02 15:04:05.999999", stamp)
					if err != nil {
						t.Errorf("%s sample %d: unparseable timestamp %q", key, i, stamp)
						continue
					}
					if i > 0 && !at.Before(previous) {
						t.Errorf("%s sample %d: %v is not older than the previous sample %v; Kea reports newest first",
							key, i, at, previous)
					}
					previous = at
				}

				if gauges[key] {
					continue
				}
				var value int
				// A string (including a duration), a float, or a negative
				// value has no sample count to check.
				if err := json.Unmarshal(samples[0][0], &value); err != nil || value < 0 {
					continue
				}
				if len(samples) != samplesFor(value) {
					t.Errorf("%s has %d samples for value %d, want %d; Kea records one sample per increment capped at 20",
						key, len(samples), value, samplesFor(value))
				}
			}
		})
	}
}

func TestDropReasonsPartitionTheDropTotalOnEveryCapture(t *testing.T) {
	// The drop reasons sum to the total on every capture, real and derived,
	// including a hot-standby standby that drops every packet. Between
	// packets received and the typed counters, the only relation asserted is
	// that the typed counters never exceed packets received
	// (docs/explanation/metrics.md, "Drop reasons and the drop total").
	for _, name := range []string{StatisticGetAll, StatisticGetAllWithFailures, StatisticGetAllStandby} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			reasons := []string{
				"pkt4-queue-full", "pkt4-parse-failed", "pkt4-processing-failed",
				"pkt4-service-disabled", "pkt4-admin-filtered", "pkt4-limit-exceeded",
				"pkt4-rfc-violation", "pkt4-not-for-us", "pkt4-duplicate",
			}
			statistics := Statistics[[][]json.RawMessage](t, name)
			value := func(key string) int {
				samples, ok := statistics[key]
				if !ok || len(samples) == 0 {
					return 0
				}
				var count int
				if err := json.Unmarshal(samples[0][0], &count); err != nil {
					t.Fatalf("%s: %v", key, err)
				}
				return count
			}
			dropTotal := value("pkt4-receive-drop")
			received := value("pkt4-received")

			// Act
			var summed int
			for _, reason := range reasons {
				summed += value(reason)
			}
			var typed int
			for key := range statistics {
				if key != "pkt4-received" && strings.HasPrefix(key, "pkt4-") && strings.HasSuffix(key, "-received") {
					typed += value(key)
				}
			}

			// Assert
			if summed != dropTotal {
				t.Errorf("drop reasons sum to %d, pkt4-receive-drop is %d; they must agree", summed, dropTotal)
			}
			if typed > received {
				t.Errorf("typed counters sum to %d but only %d packets were received", typed, received)
			}
		})
	}
}

func TestTheFailuresCaptureCarriesThePerSubnetAllocationFailKeys(t *testing.T) {
	// The derived capture exists for the subnet[N].v4-allocation-fail* keys,
	// which a healthy capture lacks (docs/explanation/metrics.md, "Allocation
	// failures are two metrics"). They are deliberately ignored rather than
	// exported, so nothing in the output would notice if they vanished from
	// the file; the capture's own content has to be checked.

	// Arrange
	statistics := Statistics[json.RawMessage](t, StatisticGetAllWithFailures)

	// Act
	var perSubnetFailures int
	for key := range statistics {
		if strings.HasPrefix(key, "subnet[") && strings.Contains(key, "v4-allocation-fail") {
			perSubnetFailures++
		}
	}

	// Assert
	if perSubnetFailures != 5 {
		t.Errorf("capture has %d subnet[N].v4-allocation-fail* keys, want 5; without them it covers nothing the real capture does not",
			perSubnetFailures)
	}
}
