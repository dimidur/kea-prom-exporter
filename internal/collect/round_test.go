package collect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for round.go: one scrape round over scrapers that only send their
// command, so a round is tested apart from what any real scraper makes of
// Kea's reply, and what the exporter reports about its own work. A command
// fails by having no reply in the fake Kea, or the error set for it.

// sendOnlyScraper is a scraper of the command name that sends the command
// and returns its error, making no metric of the reply. Describe sends
// families. Scrape logs "scraped" at debug level, with the command under
// "command", to the logger it is given.
type sendOnlyScraper struct {
	name     string
	families []*prometheus.Desc
}

// CommandName returns name.
func (s sendOnlyScraper) CommandName() string { return s.name }

// Describe sends families.
func (s sendOnlyScraper) Describe(out chan<- *prometheus.Desc) {
	for _, family := range s.families {
		out <- family
	}
}

// Scrape logs the command to log, sends it and returns its error.
func (s sendOnlyScraper) Scrape(ctx context.Context, request command, _ chan<- prometheus.Metric, log *slog.Logger) error {
	log.Debug("scraped", "command", s.name)
	_, err := request.Send(ctx)
	return err
}

func TestDescribeSendsTheRoundsOwnFamiliesThenEachScrapers(t *testing.T) {
	// The registry knows a family only once Describe sends it, so the round
	// sends its own and each scraper's, each once.

	// Arrange
	family := prometheus.NewDesc("scraper_family", "A scraper's family.", nil, nil)
	describing := sendOnlyScraper{name: "first", families: []*prometheus.Desc{family}}
	runner := newRoundRunner(nil, []scraper{describing}, logtest.QuietLogger, clocktest.Stopped)

	// Act
	described := promtest.DescribedNames(t, runner.collectorFor(t.Context()))

	// Assert
	want := []string{"kea_up", "kea_command_up", "kea_scrape_errors_total", "kea_scrape_duration_seconds", "scraper_family"}
	if !slices.Equal(described, want) {
		t.Errorf("Describe sent %v, want %v", described, want)
	}
}

// panicOf calls f and returns what it panicked with, nil when it returned.
func panicOf(f func()) (recovered any) {
	defer func() { recovered = recover() }()
	f()
	return nil
}

func TestInconsistentDescriptorsStopTheExporterAtStart(t *testing.T) {
	// A runner that describes one family two ways would fail every round, so
	// building it panics, as prometheus.MustRegister does at start.

	// Arrange
	otherUp := prometheus.NewDesc("kea_up", "Another help string.", nil, nil)
	inconsistent := sendOnlyScraper{name: "first", families: []*prometheus.Desc{otherUp}}

	// Act
	recovered := panicOf(func() {
		newRoundRunner(&collecttest.Kea{}, []scraper{inconsistent}, logtest.QuietLogger, clocktest.Stopped)
	})

	// Assert
	if recovered == nil {
		t.Error("newRoundRunner accepted scrapers that describe kea_up two ways")
	}
}

func TestCollectSendsTheCommandOfEachScraperOnceInOrder(t *testing.T) {
	// A round sends Kea each scraper's command once, in order, and nothing
	// beside them: every extra command is load on a daemon answering DHCP.

	// Arrange
	kea := &collecttest.Kea{}
	scrapers := []scraper{sendOnlyScraper{name: "first"}, sendOnlyScraper{name: "second"}}
	runner := newRoundRunner(kea, scrapers, logtest.QuietLogger, clocktest.Stopped)

	// Act
	promtest.CollectAll(runner.collectorFor(t.Context()))

	// Assert
	sent := kea.Commands()
	if want := []string{"first", "second"}; !slices.Equal(sent, want) {
		t.Errorf("Collect sent %v, want %v", sent, want)
	}
}

func TestEveryScraperLogsToTheRunnersLogger(t *testing.T) {
	// The runner passes the logger it was built with to every scraper's
	// Scrape, so what a scraper logs goes where the runner's own records go.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	scrapers := []scraper{sendOnlyScraper{name: "first"}, sendOnlyScraper{name: "second"}}
	runner := newRoundRunner(&collecttest.Kea{}, scrapers, logger, clocktest.Stopped)

	// Act
	promtest.CollectAll(runner.collectorFor(t.Context()))

	// Assert
	if logged := records.Values("scraped", "command"); !slices.Equal(logged, []string{"first", "second"}) {
		t.Errorf("the runner's logger got %q, want each scraper's command", logged)
	}
}

func TestEveryCommandRunsUnderTheRoundsContext(t *testing.T) {
	// The round's deadline is its context's: every command is sent
	// under that context, so one deadline bounds them all.

	// Arrange
	kea := &collecttest.Kea{}
	scrapers := []scraper{sendOnlyScraper{name: "first"}, sendOnlyScraper{name: "second"}}
	runner := newRoundRunner(kea, scrapers, logtest.QuietLogger, clocktest.Stopped)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	deadline, _ := ctx.Deadline()

	// Act
	promtest.CollectAll(runner.collectorFor(ctx))

	// Assert
	calls := kea.Calls()
	if len(calls) != 2 {
		t.Fatalf("Collect sent %d commands, want 2", len(calls))
	}
	for _, call := range calls {
		if !call.Deadline.Equal(deadline) || call.CtxErr != nil {
			t.Errorf("%s reached the client with deadline %v and error %v, want the round's context's %v, not yet passed",
				call.Command, call.Deadline, call.CtxErr, deadline)
		}
	}
}

func TestARoundWhoseDeadlineHasPassedIsKeaDown(t *testing.T) {
	// A round that runs out of time has failed its commands: kea_up says so,
	// and each command is counted as failed.

	// Arrange
	runner := runnerOf(answeringKea(), logtest.QuietLogger)
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()

	// Act
	families := promtest.Gather(t, runner.collectorFor(ctx))

	// Assert
	if got := promtest.SumOf(families, "kea_up"); got != 0 {
		t.Errorf("kea_up = %v, want 0 for a round out of time", got)
	}
	if got := promtest.SumOf(families, "kea_scrape_errors_total"); got != 1 {
		t.Errorf("kea_scrape_errors_total = %v, want the command counted as failed", got)
	}
}

func TestScrapeErrorCountSurvivesASuccess(t *testing.T) {
	// kea_scrape_errors_total is a counter: a successful scrape after failed
	// ones must keep the count, because a drop reads to Prometheus as a
	// counter reset and corrupts rate() and increase().

	// Arrange: a command that fails three scrapes, then is answered.
	kea := &collecttest.Kea{}
	runner := runnerOf(kea, logtest.QuietLogger)
	for range 3 {
		promtest.CollectAll(runner.collectorFor(t.Context()))
	}
	kea.Replies = map[string]json.RawMessage{"first": json.RawMessage(`{}`)}

	// Act
	families := promtest.Gather(t, runner.collectorFor(t.Context()))

	// Assert
	if got := promtest.SumOf(families, "kea_command_up"); got != 1 {
		t.Errorf("kea_command_up = %v after a success, want 1", got)
	}
	if got := promtest.SumOf(families, "kea_scrape_errors_total"); got != 3 {
		t.Errorf("kea_scrape_errors_total = %v after a success, want the 3 earlier failures kept", got)
	}
}

func TestPartialFailureIsVisible(t *testing.T) {
	// When one command fails and the rest succeed, kea_up must be 0, since
	// the alternative is reporting healthy while part of the metric set is
	// missing. The per-command series and the log must blame the command that
	// failed, not the one that worked, and the log record is an error, so
	// --log-level=error still shows it.
	tests := []struct {
		name             string
		failingIsFirst   bool
		failing, working string
	}{
		{"the first fails", true, "first", "second"},
		{"the second fails", false, "second", "first"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange: a Kea that answers the working command and fails the
			// other with failure.
			failure := errors.New("refused")
			kea := &collecttest.Kea{
				Replies: map[string]json.RawMessage{testCase.working: json.RawMessage(`{}`)},
				Errs:    map[string]error{testCase.failing: failure},
			}
			failing := sendOnlyScraper{name: testCase.failing}
			working := sendOnlyScraper{name: testCase.working}
			scrapers := []scraper{working, failing}
			if testCase.failingIsFirst {
				scrapers = []scraper{failing, working}
			}
			logger, records := logtest.CapturingLogger(slog.LevelInfo)
			runner := newRoundRunner(kea, scrapers, logger, clocktest.Stopped)

			// Act
			families := promtest.Gather(t, runner.collectorFor(t.Context()))

			// Assert
			if got := promtest.SumOf(families, "kea_up"); got != 0 {
				t.Errorf("kea_up = %v, want 0", got)
			}
			up := promtest.ValuesByLabel(families, "kea_command_up", "command")
			errs := promtest.ValuesByLabel(families, "kea_scrape_errors_total", "command")
			if up[testCase.failing] != 0 || up[testCase.working] != 1 || len(up) != 2 {
				t.Errorf("kea_command_up = %v, want %s 0 and %s 1", up, testCase.failing, testCase.working)
			}
			if errs[testCase.failing] != 1 || errs[testCase.working] != 0 || len(errs) != 2 {
				t.Errorf("kea_scrape_errors_total = %v, want %s 1 and %s 0", errs, testCase.failing, testCase.working)
			}
			kept := records.All()
			if len(kept) != 1 || kept[0].Level != slog.LevelError || kept[0].Message != "control command failed" ||
				kept[0].Attrs["command"].String() != testCase.failing || kept[0].Attrs["err"].String() != failure.Error() {
				t.Errorf("logged %+v, want one error blaming %s for %v, and nothing against %s",
					kept, testCase.failing, failure, testCase.working)
			}
		})
	}
}

func TestOnlyAFailureOnKeasSideIsCountedAndLogged(t *testing.T) {
	// A command cancelled by whoever the round runs for, such as a scrape
	// whose client went away, says nothing about Kea: counted, it would raise
	// kea_scrape_errors_total for every later scrape and fire an alert on its
	// increase. A command whose deadline passed is Kea too slow, and counts.
	// Either way the round itself did not get its metrics, so kea_up is 0.
	tests := []struct {
		name      string
		err       error
		wantCount float64
	}{
		{"cancelled", fmt.Errorf("kea call: %w", context.Canceled), 0},
		{"out of time", fmt.Errorf("kea call: %w", context.DeadlineExceeded), 1},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := &collecttest.Kea{Errs: map[string]error{"first": testCase.err}}
			logger, records := logtest.CapturingLogger(slog.LevelInfo)
			runner := runnerOf(kea, logger)

			// Act
			families := promtest.Gather(t, runner.collectorFor(t.Context()))

			// Assert
			if got := promtest.SumOf(families, "kea_scrape_errors_total"); got != testCase.wantCount {
				t.Errorf("kea_scrape_errors_total = %v, want %v", got, testCase.wantCount)
			}
			if logged := float64(len(records.All())); logged != testCase.wantCount {
				t.Errorf("logged %+v, want %v records", records.All(), testCase.wantCount)
			}
			if got := promtest.SumOf(families, "kea_up"); got != 0 {
				t.Errorf("kea_up = %v, want 0 for a round without its metrics", got)
			}
		})
	}
}

func TestEveryCommandSucceedingIsKeaUp(t *testing.T) {
	// kea_up is the metric alerts are built on; with every command answered
	// it must say 1.

	// Arrange
	kea := answeringKea()
	runner := runnerOf(kea, logtest.QuietLogger)

	// Act
	families := promtest.Gather(t, runner.collectorFor(t.Context()))

	// Assert
	if got := promtest.SumOf(families, "kea_up"); got != 1 {
		t.Errorf("kea_up = %v, want 1 when every command succeeds", got)
	}
}

func TestScrapeDurationSpansEveryCommand(t *testing.T) {
	// kea_scrape_duration_seconds says whether the exporter or Kea is the
	// slow part, so it runs from before the first command to after the last.
	// A scrape that failed or timed out is exactly the one worth timing, so
	// the measurement must not be conditional on success.
	tests := []struct {
		name    string
		replies map[string]json.RawMessage
	}{
		{"Kea up", map[string]json.RawMessage{"first": json.RawMessage(`{}`), "second": json.RawMessage(`{}`)}},
		{"Kea down", nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange: every command takes one second of a clock that moves
			// only then.
			clock := &clocktest.Clock{}
			kea := &collecttest.Kea{Replies: testCase.replies, OnCall: func(string) { clock.Advance(time.Second) }}
			scrapers := []scraper{sendOnlyScraper{name: "first"}, sendOnlyScraper{name: "second"}}
			runner := newRoundRunner(kea, scrapers, logtest.QuietLogger, clock.Now)

			// Act
			got := promtest.SumGathered(t, runner.collectorFor(t.Context()), "kea_scrape_duration_seconds")

			// Assert
			if got != 2 {
				t.Errorf("kea_scrape_duration_seconds = %v, want 2, one second per command", got)
			}
		})
	}
}

func TestConcurrentScrapesCountEveryFailure(t *testing.T) {
	// Overlapping scrapes each run a round, concurrently, so the failure
	// count must be safe under that: an unsynchronised increment is what
	// `go test -race` flags here, and a lost one shows in the count.

	// Arrange
	runner := runnerOf(&collecttest.Kea{}, logtest.QuietLogger)
	const scrapes = 8

	// Act
	var running sync.WaitGroup
	for range scrapes {
		running.Go(func() { promtest.CollectAll(runner.collectorFor(t.Context())) })
	}
	running.Wait()

	// Assert
	if got := promtest.SumGathered(t, runner.collectorFor(t.Context()), "kea_scrape_errors_total"); got != scrapes+1 {
		t.Errorf("kea_scrape_errors_total = %v after %d failing scrapes and the one that read it, want %d", got, scrapes, scrapes+1)
	}
}
