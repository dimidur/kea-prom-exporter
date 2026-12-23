package collect

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	dto "github.com/prometheus/client_model/go"
)

// Tests for gather.go: one round gathered within its caller's deadline. The
// timing tests run in a synctest bubble, whose clock moves only when every
// goroutine in it is blocked.

// runnerOf returns the round runner that sends caller the command "first",
// making no metric of the reply, and logs to log.
func runnerOf(caller Caller, log *slog.Logger) *RoundRunner {
	return newRoundRunner(caller, []scraper{sendOnly("first")}, log, clocktest.Stopped)
}

// answeringKea is a Kea that answers the command "first".
func answeringKea() *collecttest.Kea {
	return &collecttest.Kea{Replies: map[string]json.RawMessage{"first": json.RawMessage(`{}`)}}
}

// gathered is what one Gather returned.
type gathered struct {
	families []*dto.MetricFamily
	err      error
}

// keaUpOf is the kea_up a gather yielded, failing the test if it failed.
func keaUpOf(t *testing.T, result gathered) float64 {
	t.Helper()
	if result.err != nil {
		t.Fatalf("gather failed: %v", result.err)
	}
	return promtest.SumOf(result.families, "kea_up")
}

func TestARoundEndsShortOfItsCallersDeadline(t *testing.T) {
	// A round has to report before its caller's deadline passes, so its
	// commands run out of time answerMargin earlier, or half way to that
	// deadline when it is closer: a round given no time at all could only
	// fail. A deadline already passed is never moved later.
	tests := []struct {
		name    string
		timeout time.Duration
		want    time.Duration
	}{
		{"a deadline far off", 2 * time.Second, 2*time.Second - answerMargin},
		{"a deadline closer than twice the margin", 150 * time.Millisecond, 75 * time.Millisecond},
		{"a deadline already passed", -time.Second, -time.Second},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				kea := answeringKea()
				runner := runnerOf(kea, logtest.QuietLogger)
				start := time.Now()
				ctx, cancel := context.WithDeadline(t.Context(), start.Add(testCase.timeout))
				defer cancel()

				// Act
				_, _ = runner.Gather(ctx)

				// Assert
				calls := kea.Calls()
				if len(calls) != 1 || calls[0].Deadline.Sub(start) != testCase.want {
					t.Errorf("calls = %+v, want one with its deadline %v after the gather began", calls, testCase.want)
				}
			})
		})
	}
}

func TestARoundOfACallerWithoutADeadlineHasNone(t *testing.T) {
	// A round takes its deadline from its caller and invents none, so a
	// caller without one is bounded only by the Kea client's own timeout.

	// Arrange
	kea := answeringKea()
	runner := runnerOf(kea, logtest.QuietLogger)

	// Act
	_, _ = runner.Gather(t.Context())

	// Assert
	if calls := kea.Calls(); len(calls) != 1 || !calls[0].Deadline.IsZero() {
		t.Errorf("calls = %+v, want one without a deadline", calls)
	}
}

func TestARoundOfAHungKeaReportsItDownInTime(t *testing.T) {
	// A Kea that never answers is the failure kea_up exists to report: the
	// round ends before its caller's deadline with kea_up 0, not with
	// nothing.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		runner := runnerOf(collecttest.HangingKea{}, logtest.QuietLogger)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		start := time.Now()

		// Act
		families, err := runner.Gather(ctx)

		// Assert
		if waited := time.Since(start); waited != 2*time.Second-answerMargin {
			t.Errorf("the gather took %v, want %v", waited, 2*time.Second-answerMargin)
		}
		if up := keaUpOf(t, gathered{families, err}); up != 0 {
			t.Errorf("kea_up = %v, want 0", up)
		}
	})
}

func TestARoundEndsWhenItsCallerIsCancelled(t *testing.T) {
	// Nobody else waits on a round, so a caller that gives up, such as a
	// scrape whose client went away, takes its round with it rather than
	// leave it running against Kea.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		runner := runnerOf(collecttest.HangingKea{}, logtest.QuietLogger)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan gathered, 1)
		go func() {
			families, err := runner.Gather(ctx)
			done <- gathered{families, err}
		}()
		synctest.Wait()

		// Act
		cancel()
		synctest.Wait()

		// Assert
		select {
		case result := <-done:
			if up := keaUpOf(t, result); up != 0 {
				t.Errorf("kea_up = %v, want 0 for a round cut short", up)
			}
		default:
			t.Error("the round is still running after its caller was cancelled")
		}
	})
}

func TestOverlappingCallersEachRunARoundOfTheirOwn(t *testing.T) {
	// Each caller's round runs under its own deadline and reports only what
	// it saw, as each scrape of node_exporter and mysqld_exporter does, so
	// no scraper is handed a round run under another's deadline. Both rounds
	// reach Kea before either is answered, which rounds run one after the
	// other never would.

	// Arrange
	kea := answeringKea()
	arrived := make(chan struct{}, 2)
	release := make(chan struct{})
	kea.OnCall = func(string) {
		arrived <- struct{}{}
		<-release
	}
	runner := runnerOf(kea, logtest.QuietLogger)
	results := make(chan gathered, 2)

	// Act
	for range 2 {
		go func() {
			families, err := runner.Gather(t.Context())
			results <- gathered{families, err}
		}()
	}
	for range 2 {
		select {
		case <-arrived:
		case <-time.After(5 * time.Second):
			t.Fatal("only one round reached Kea while the other was held: rounds do not run at once")
		}
	}
	close(release)

	// Assert
	for range 2 {
		if up := keaUpOf(t, <-results); up != 1 {
			t.Errorf("kea_up = %v, want each round's 1", up)
		}
	}
	if sent := kea.Commands(); len(sent) != 2 {
		t.Errorf("Kea was sent %v for two overlapping gathers, want a round each", sent)
	}
}

func TestACallFitsWithTwiceTheLastCallsTimeLeft(t *testing.T) {
	// A call starts only with twice the last call's time left before the
	// deadline, a first call whenever the deadline has not passed, and any
	// call without a deadline: a call that cannot end in time would leave
	// the round no time to report it.
	tests := []struct {
		name         string
		left         time.Duration
		hasDeadline  bool
		lastCallTook time.Duration
		want         bool
	}{
		{"no deadline", 0, false, time.Hour, true},
		{"a first call before the deadline", time.Second, true, 0, true},
		{"a first call past the deadline", -time.Second, true, 0, false},
		{"more than twice left", 3 * time.Second, true, time.Second, true},
		{"exactly twice left", 2 * time.Second, true, time.Second, true},
		{"less than twice left", time.Second, true, time.Second, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				ctx := t.Context()
				if testCase.hasDeadline {
					var cancel context.CancelFunc
					ctx, cancel = context.WithDeadline(ctx, time.Now().Add(testCase.left))
					defer cancel()
				}

				// Act
				fits := nextCallFits(ctx, testCase.lastCallTook)

				// Assert
				if fits != testCase.want {
					t.Errorf("nextCallFits = %v, want %v", fits, testCase.want)
				}
			})
		})
	}
}
