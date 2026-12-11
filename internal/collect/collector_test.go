package collect_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for collector.go: one scrape round over fake scrapers, and what the
// exporter reports about its own work.

// errNoReply is the error of a command that got no reply.
var errNoReply = errors.New("no reply")

// fakeScraper is a scraper that sends its command and fails with err,
// exporting nothing, so a round is tested apart from what any real scraper
// makes of Kea's reply.
type fakeScraper struct {
	name string
	err  error
}

// Command is the command the scraper is named after.
func (s fakeScraper) Command() string { return s.name }

// Describe sends nothing: the scraper exports no family.
func (fakeScraper) Describe(chan<- *prometheus.Desc) {}

// Scrape sends the command and returns err, whatever Kea answers.
func (s fakeScraper) Scrape(ctx context.Context, command collect.Command, _ chan<- prometheus.Metric, _ *slog.Logger) error {
	_, _ = command.Send(ctx)
	return s.err
}

// describingScraper is a scraper that exports one family and otherwise does
// what the fake scraper does.
type describingScraper struct {
	fakeScraper
	family *prometheus.Desc
}

// Describe sends the scraper's one family.
func (s describingScraper) Describe(out chan<- *prometheus.Desc) { out <- s.family }

func TestDescribeSendsTheRoundsOwnFamiliesThenEachScrapers(t *testing.T) {
	// The registry knows a family only once Describe sends it, so the round
	// sends its own and each scraper's, each once.

	// Arrange
	family := prometheus.NewDesc("scraper_family", "A scraper's family.", nil, nil)
	collector := collect.NewCollector(nil, collect.Scrapers{describingScraper{fakeScraper{name: "first"}, family}},
		logtest.QuietLogger, clocktest.Stopped)

	// Act
	described := promtest.DescribedNames(t, collector)

	// Assert
	want := []string{"kea_up", "kea_command_up", "kea_scrape_errors_total", "kea_scrape_duration_seconds", "scraper_family"}
	if !slices.Equal(described, want) {
		t.Errorf("Describe sent %v, want %v", described, want)
	}
}

func TestCollectSendsTheCommandOfEachScraperOnceInOrder(t *testing.T) {
	// MaxScrapeDuration, and through it the shutdown grace, counts one
	// command per scraper. A command sent twice, or one the round sends
	// beside its scrapers, would let a shutdown cut off a scrape still in
	// flight.

	// Arrange
	kea := &collecttest.Kea{}
	collector := collect.NewCollector(kea, collect.Scrapers{fakeScraper{name: "first"}, fakeScraper{name: "second"}},
		logtest.QuietLogger, clocktest.Stopped)

	// Act
	promtest.CollectAll(collector)

	// Assert
	var sent []string
	for _, call := range kea.Calls() {
		sent = append(sent, call.Command)
	}
	if want := []string{"first", "second"}; !slices.Equal(sent, want) {
		t.Errorf("Collect sent %v, want %v", sent, want)
	}
}

// loggingScraper is a scraper that logs its command to the logger its
// scrape is given, and otherwise does what the fake scraper does.
type loggingScraper struct{ fakeScraper }

// Scrape logs the scraper's command to log, then sends the command.
func (s loggingScraper) Scrape(ctx context.Context, command collect.Command, out chan<- prometheus.Metric, log *slog.Logger) error {
	log.Info("scraped", "command", s.name)
	return s.fakeScraper.Scrape(ctx, command, out, log)
}

func TestEveryScraperLogsToTheCollectorsLogger(t *testing.T) {
	// The collector passes the logger it was built with to every scraper's
	// Scrape, so what a scraper logs goes where the collector's own records
	// go.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelInfo)
	scrapers := collect.Scrapers{loggingScraper{fakeScraper{name: "first"}}, loggingScraper{fakeScraper{name: "second"}}}
	collector := collect.NewCollector(&collecttest.Kea{}, scrapers, logger, clocktest.Stopped)

	// Act
	promtest.CollectAll(collector)

	// Assert
	if logged := records.Values("scraped", "command"); !slices.Equal(logged, []string{"first", "second"}) {
		t.Errorf("the collector's logger got %q, want each scraper's command", logged)
	}
}

func TestCollectLeavesEachCommandItsOwnDeadline(t *testing.T) {
	// A Caller sets each call's own deadline, and the round passes a context
	// without one. A deadline Collect set would be shared by every command,
	// so a slow first command would eat into the time of the ones after it.
	// This is the round's half of that contract.

	// Arrange
	kea := &collecttest.Kea{}
	collector := collect.NewCollector(kea, collect.Scrapers{fakeScraper{name: "first"}, fakeScraper{name: "second"}},
		logtest.QuietLogger, clocktest.Stopped)

	// Act
	promtest.CollectAll(collector)

	// Assert
	calls := kea.Calls()
	if len(calls) != 2 {
		t.Fatalf("Collect sent %d commands, want 2", len(calls))
	}
	for _, call := range calls {
		if call.HadDeadline {
			t.Errorf("%s reached the client with a deadline already on its context", call.Command)
		}
		if call.CtxErr != nil {
			t.Errorf("%s reached the client with its context already done: %v", call.Command, call.CtxErr)
		}
	}
}

func TestMaxScrapeDurationIsEveryScrapersCommandAtItsTimeout(t *testing.T) {
	// The shutdown grace is built on this bound. A scrape whose commands each
	// run to their timeout must fit inside it, so the bound grows with every
	// scraper added.
	for _, count := range []int{1, 3} {
		t.Run(fmt.Sprintf("%d scrapers", count), func(t *testing.T) {
			// Arrange
			scrapers := make(collect.Scrapers, count)
			for i := range scrapers {
				scrapers[i] = fakeScraper{name: "command"}
			}
			collector := collect.NewCollector(nil, scrapers, logtest.QuietLogger, clocktest.Stopped)

			// Act
			got := collector.MaxScrapeDuration(time.Second)

			// Assert
			if want := time.Duration(count) * time.Second; got != want {
				t.Errorf("MaxScrapeDuration(1s) over %d scrapers = %v, want %v", count, got, want)
			}
		})
	}
}

func TestScrapeErrorCountSurvivesASuccess(t *testing.T) {
	// kea_scrape_errors_total is a counter: a successful scrape after failed
	// ones must keep the count, because a drop reads to Prometheus as a
	// counter reset and corrupts rate() and increase().

	// Arrange: a scraper that fails three scrapes, then succeeds.
	flaky := &flakyScraper{failures: 3}
	collector := collect.NewCollector(&collecttest.Kea{}, collect.Scrapers{flaky}, logtest.QuietLogger, clocktest.Stopped)
	for range 3 {
		promtest.CollectAll(collector)
	}

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.SumOf(families, "kea_command_up"); got != 1 {
		t.Errorf("kea_command_up = %v after a success, want 1", got)
	}
	if got := promtest.SumOf(families, "kea_scrape_errors_total"); got != 3 {
		t.Errorf("kea_scrape_errors_total = %v after a success, want the 3 earlier failures kept", got)
	}
}

// flakyScraper fails its first failures scrapes and succeeds after.
type flakyScraper struct {
	fakeScraper
	failures int
}

// Scrape fails while failures remain.
func (s *flakyScraper) Scrape(_ context.Context, _ collect.Command, _ chan<- prometheus.Metric, _ *slog.Logger) error {
	if s.failures > 0 {
		s.failures--
		return errNoReply
	}
	return nil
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
			// Arrange
			failing := fakeScraper{name: testCase.failing, err: errNoReply}
			working := fakeScraper{name: testCase.working}
			scrapers := collect.Scrapers{working, failing}
			if testCase.failingIsFirst {
				scrapers = collect.Scrapers{failing, working}
			}
			logger, records := logtest.CapturingLogger(slog.LevelInfo)
			collector := collect.NewCollector(&collecttest.Kea{}, scrapers, logger, clocktest.Stopped)

			// Act
			families := promtest.Gather(t, collector)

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
				kept[0].Attrs["command"].String() != testCase.failing || kept[0].Attrs["err"].String() != errNoReply.Error() {
				t.Errorf("logged %+v, want one error blaming %s for %v, and nothing against %s",
					kept, testCase.failing, errNoReply, testCase.working)
			}
		})
	}
}

func TestEveryCommandSucceedingIsKeaUp(t *testing.T) {
	// kea_up is the metric alerts are built on; with every command answered
	// it must say 1.

	// Arrange
	collector := collect.NewCollector(&collecttest.Kea{}, collect.Scrapers{fakeScraper{name: "first"}},
		logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := promtest.Gather(t, collector)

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
		name string
		err  error
	}{
		{"Kea up", nil},
		{"Kea down", errNoReply},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange: every command takes one second of a clock that moves
			// only then.
			clock := &clocktest.Clock{}
			kea := &collecttest.Kea{OnCall: func(string) { clock.Advance(time.Second) }}
			scrapers := collect.Scrapers{
				fakeScraper{name: "first", err: testCase.err},
				fakeScraper{name: "second", err: testCase.err},
			}
			collector := collect.NewCollector(kea, scrapers, logtest.QuietLogger, clock.Now)

			// Act
			got := promtest.SumGathered(t, collector, "kea_scrape_duration_seconds")

			// Assert
			if got != 2 {
				t.Errorf("kea_scrape_duration_seconds = %v, want 2, one second per command", got)
			}
		})
	}
}

func TestConcurrentScrapesCountEveryFailure(t *testing.T) {
	// Prometheus may call Collect concurrently when scrapes overlap, so the
	// failure count must be safe under that: an unsynchronised increment is
	// what `go test -race` flags here, and a lost one shows in the count.

	// Arrange
	collector := collect.NewCollector(&collecttest.Kea{}, collect.Scrapers{fakeScraper{name: "first", err: errNoReply}},
		logtest.QuietLogger, clocktest.Stopped)
	const scrapes = 8

	// Act
	var running sync.WaitGroup
	for range scrapes {
		running.Go(func() { promtest.CollectAll(collector) })
	}
	running.Wait()

	// Assert
	if got := promtest.SumGathered(t, collector, "kea_scrape_errors_total"); got != scrapes+1 {
		t.Errorf("kea_scrape_errors_total = %v after %d failing scrapes and the one that read it, want %d", got, scrapes, scrapes+1)
	}
}
