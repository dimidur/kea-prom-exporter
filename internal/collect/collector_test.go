package collect_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/control"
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
func (s fakeScraper) Scrape(ctx context.Context, command control.Command, _ chan<- prometheus.Metric) error {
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
	collector := collect.New(nil, []collect.Scraper{describingScraper{fakeScraper{name: "first"}, family}},
		logtest.QuietLogger, clocktest.Stopped)
	want := []string{"kea_up", "kea_command_up", "kea_scrape_errors_total", "kea_scrape_duration_seconds", "scraper_family"}

	// Act
	sent := make(chan *prometheus.Desc, len(want)+1)
	collector.Describe(sent)
	close(sent)

	// Assert
	var described []string
	for desc := range sent {
		for _, name := range want {
			if strings.Contains(desc.String(), `fqName: "`+name+`"`) {
				described = append(described, name)
			}
		}
	}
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
	collector := collect.New(kea, []collect.Scraper{fakeScraper{name: "first"}, fakeScraper{name: "second"}},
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

func TestCollectLeavesEachCommandItsOwnDeadline(t *testing.T) {
	// A Caller sets each call's own deadline, and the round passes a context
	// without one. A deadline Collect set would be shared by every command,
	// so a slow first command would eat into the time of the ones after it.
	// This is the round's half of that contract.

	// Arrange
	kea := &collecttest.Kea{}
	collector := collect.New(kea, []collect.Scraper{fakeScraper{name: "first"}, fakeScraper{name: "second"}},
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
	for _, scrapers := range []int{1, 3} {
		t.Run(fmt.Sprintf("%d scrapers", scrapers), func(t *testing.T) {
			// Arrange
			round := make([]collect.Scraper, scrapers)
			for i := range round {
				round[i] = fakeScraper{name: "command"}
			}
			collector := collect.New(nil, round, logtest.QuietLogger, clocktest.Stopped)

			// Act
			got := collector.MaxScrapeDuration(time.Second)

			// Assert
			if want := time.Duration(scrapers) * time.Second; got != want {
				t.Errorf("MaxScrapeDuration(1s) over %d scrapers = %v, want %v", scrapers, got, want)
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
	collector := collect.New(&collecttest.Kea{}, []collect.Scraper{flaky}, logtest.QuietLogger, clocktest.Stopped)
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
func (s *flakyScraper) Scrape(_ context.Context, _ control.Command, _ chan<- prometheus.Metric) error {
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
	// failed, not the one that worked, and the log line is an error, so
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
			scrapers := []collect.Scraper{working, failing}
			if testCase.failingIsFirst {
				scrapers = []collect.Scraper{failing, working}
			}
			logger, logs := logtest.CapturingLogger(slog.LevelInfo)
			collector := collect.New(&collecttest.Kea{}, scrapers, logger, clocktest.Stopped)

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
			wantLine := `level=ERROR msg="control command failed" command=` + testCase.failing + ` err="` + errNoReply.Error() + `"`
			if logged := logs.String(); !strings.Contains(logged, wantLine) || strings.Contains(logged, "command="+testCase.working) {
				t.Errorf("log = %q, want %s, and nothing against %s", logged, wantLine, testCase.working)
			}
		})
	}
}

func TestEveryCommandSucceedingIsKeaUp(t *testing.T) {
	// kea_up is the metric alerts are built on; with every command answered
	// it must say 1.

	// Arrange
	collector := collect.New(&collecttest.Kea{}, []collect.Scraper{fakeScraper{name: "first"}},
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
			scrapers := []collect.Scraper{
				fakeScraper{name: "first", err: testCase.err},
				fakeScraper{name: "second", err: testCase.err},
			}
			collector := collect.New(kea, scrapers, logtest.QuietLogger, clock.Now)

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
	collector := collect.New(&collecttest.Kea{}, []collect.Scraper{fakeScraper{name: "first", err: errNoReply}},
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
