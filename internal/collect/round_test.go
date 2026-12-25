package collect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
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
// commands, so a round is tested apart from what any real scraper makes of
// Kea's reply, and what the exporter reports about its own work. A command
// fails by having no reply in the fake Kea, or the error set for it. What a
// command's health carries across rounds is command_health_test.go.

// fakeScraper is a scraper of the commands it declares that makes no metric.
// Describe sends families. Scrape logs "scraped" at debug level, with each
// command under "command", to the logger it is given, hands the round's
// readings to readings while it is not nil, then runs script, or while
// script is nil sends each command, and returns read.
type fakeScraper struct {
	commands []string
	families []*prometheus.Desc
	readings func(readings *roundReadings)
	script   func(ctx context.Context, recorder *outcomeRecorder)
	read     pagedRead
}

// sendOnly returns the fakeScraper of name alone that sends it.
func sendOnly(name string) fakeScraper { return fakeScraper{commands: []string{name}} }

// Commands returns commands.
func (s fakeScraper) Commands() []string { return s.commands }

// Describe sends families.
func (s fakeScraper) Describe(out chan<- *prometheus.Desc) {
	for _, family := range s.families {
		out <- family
	}
}

// Scrape logs each command to log, hands readings to s.readings, then runs
// script or sends each command through recorder, and returns read.
func (s fakeScraper) Scrape(ctx context.Context, recorder *outcomeRecorder, readings *roundReadings, _ chan<- prometheus.Metric, log *slog.Logger) pagedRead {
	for _, name := range s.commands {
		log.Debug("scraped", "command", name)
	}
	if s.readings != nil {
		s.readings(readings)
	}
	if s.script != nil {
		s.script(ctx, recorder)
		return s.read
	}
	for _, name := range s.commands {
		_, _ = recorder.Call(ctx, name, nil)
	}
	return s.read
}

// sendBoth is a script that sends first and second.
func sendBoth(ctx context.Context, recorder *outcomeRecorder) {
	_, _ = recorder.Call(ctx, "first", nil)
	_, _ = recorder.Call(ctx, "second", nil)
}

// sendFirst is a script that sends first.
func sendFirst(ctx context.Context, recorder *outcomeRecorder) {
	_, _ = recorder.Call(ctx, "first", nil)
}

func TestAFailureIsBlamedOnTheCommandItCameFrom(t *testing.T) {
	// A scraper that sends two commands may see one fail and the other
	// succeed: the failure fails the scrape, and only its own command's
	// series and log record say so.

	// Arrange
	kea := &collecttest.Kea{
		Replies: map[string]json.RawMessage{"first": json.RawMessage(`{}`)},
		Errs:    map[string]error{"second": errors.New("refused")},
	}
	logger, records := logtest.CapturingLogger(slog.LevelInfo)
	both := fakeScraper{commands: []string{"first", "second"}, script: sendBoth}
	runner := newRoundRunner(kea, []scraper{both}, logger, clocktest.Stopped)

	// Act
	families := promtest.Gather(t, runner.collectorFor(t.Context()))

	// Assert
	up := promtest.ValuesByLabel(families, "kea_command_up", "command")
	errs := promtest.ValuesByLabel(families, "kea_scrape_errors_total", "command")
	if promtest.SumOf(families, "kea_up") != 0 || !maps.Equal(up, map[string]float64{"first": 1, "second": 0}) ||
		!maps.Equal(errs, map[string]float64{"first": 0, "second": 1}) {
		t.Errorf("kea_up %v, kea_command_up %v, kea_scrape_errors_total %v; want 0, and only second failed",
			promtest.SumOf(families, "kea_up"), up, errs)
	}
	if logged := records.Values("control command failed", "command"); !slices.Equal(logged, []string{"second"}) {
		t.Errorf("logged failures of %q, want second alone", logged)
	}
}

func TestAStaleFailureFailsItsCommandButNotTheScrape(t *testing.T) {
	// A scraper that sent the metrics it read last in place of new ones has
	// a scrape's worth of metrics: kea_up stays 1, and the failure shows in
	// its command's series and the log.

	// Arrange
	kea := &collecttest.Kea{}
	stale := fakeScraper{commands: []string{"first"}, script: func(ctx context.Context, recorder *outcomeRecorder) {
		if _, err := recorder.Call(ctx, "first", nil); err != nil {
			recorder.Stale("first", err)
		}
	}}
	logger, records := logtest.CapturingLogger(slog.LevelInfo)
	runner := newRoundRunner(kea, []scraper{stale}, logger, clocktest.Stopped)

	// Act
	families := promtest.Gather(t, runner.collectorFor(t.Context()))

	// Assert
	if promtest.SumOf(families, "kea_up") != 1 || promtest.SumOf(families, "kea_command_up") != 0 ||
		promtest.SumOf(families, "kea_scrape_errors_total") != 1 {
		t.Errorf("kea_up %v, kea_command_up %v, kea_scrape_errors_total %v; want 1, 0 and 1",
			promtest.SumOf(families, "kea_up"), promtest.SumOf(families, "kea_command_up"),
			promtest.SumOf(families, "kea_scrape_errors_total"))
	}
	if logged := records.Values("control command failed", "command"); !slices.Equal(logged, []string{"first"}) {
		t.Errorf("logged failures of %q, want first", logged)
	}
}

func TestACommandNeverSentIsNeitherUpNorDown(t *testing.T) {
	// A scraper need not send every command it declares in every round. A
	// command not yet sent fails no scrape, and has no kea_command_up: there
	// is no attempt for it to report.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"first": json.RawMessage(`{}`)}}
	firstOnly := fakeScraper{commands: []string{"first", "second"}, script: sendFirst}
	runner := newRoundRunner(kea, []scraper{firstOnly}, logtest.QuietLogger, clocktest.Stopped)

	// Act
	families := promtest.Gather(t, runner.collectorFor(t.Context()))

	// Assert
	if up := promtest.ValuesByLabel(families, "kea_command_up", "command"); !maps.Equal(up, map[string]float64{"first": 1}) ||
		promtest.SumOf(families, "kea_up") != 1 || promtest.SumOf(families, "kea_scrape_errors_total") != 0 {
		t.Errorf("kea_command_up %v, kea_up %v, kea_scrape_errors_total %v; want first alone up, kea_up 1 and no failure",
			up, promtest.SumOf(families, "kea_up"), promtest.SumOf(families, "kea_scrape_errors_total"))
	}
}

func TestACommandNotSentReportsItsLastAttemptAndFailsNoScrape(t *testing.T) {
	// A command not sent in a round fails no scrape, and the round reports
	// its health as its last attempt left it.

	// Arrange: second fails in one round, then is not sent.
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"first": json.RawMessage(`{}`)}}
	sendSecond := true
	sometimes := fakeScraper{commands: []string{"first", "second"}, script: func(ctx context.Context, recorder *outcomeRecorder) {
		if sendSecond {
			sendBoth(ctx, recorder)
			return
		}
		sendFirst(ctx, recorder)
	}}
	runner := newRoundRunner(kea, []scraper{sometimes}, logtest.QuietLogger, clocktest.Stopped)
	promtest.CollectAll(runner.collectorFor(t.Context()))
	sendSecond = false

	// Act
	families := promtest.Gather(t, runner.collectorFor(t.Context()))

	// Assert
	up := promtest.ValuesByLabel(families, "kea_command_up", "command")
	errs := promtest.ValuesByLabel(families, "kea_scrape_errors_total", "command")
	if !maps.Equal(up, map[string]float64{"first": 1, "second": 0}) || errs["second"] != 1 || promtest.SumOf(families, "kea_up") != 1 {
		t.Errorf("kea_command_up %v, kea_scrape_errors_total %v, kea_up %v; want second 0 with its one failure, and kea_up 1",
			up, errs, promtest.SumOf(families, "kea_up"))
	}
}

func TestAnUndeclaredCommandIsNotSentAndFailsTheScrapersCommands(t *testing.T) {
	// A round reports only the commands its scrapers declare, so a scraper
	// that sends one it did not declare must not reach Kea with it, and must
	// not look healthy: each command it declares fails, and the log says
	// why.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"first": json.RawMessage(`{}`), "other": json.RawMessage(`{}`)}}
	straying := fakeScraper{commands: []string{"first"}, script: func(ctx context.Context, recorder *outcomeRecorder) {
		sendFirst(ctx, recorder)
		_, _ = recorder.Call(ctx, "other", nil)
	}}
	logger, records := logtest.CapturingLogger(slog.LevelInfo)
	runner := newRoundRunner(kea, []scraper{straying}, logger, clocktest.Stopped)

	// Act
	families := promtest.Gather(t, runner.collectorFor(t.Context()))

	// Assert
	if sent := kea.Commands(); !slices.Equal(sent, []string{"first"}) {
		t.Errorf("Kea was sent %v, want first alone", sent)
	}
	if promtest.SumOf(families, "kea_up") != 0 || promtest.SumOf(families, "kea_command_up") != 0 {
		t.Errorf("kea_up %v, kea_command_up %v; want both 0",
			promtest.SumOf(families, "kea_up"), promtest.SumOf(families, "kea_command_up"))
	}
	kept := records.All()
	if len(kept) != 1 {
		t.Fatalf("logged %+v, want one failure", kept)
	}
	logged, isErr := kept[0].Attrs["err"].Any().(error)
	if !isErr || !errors.Is(logged, errUndeclaredCommand) || !strings.HasSuffix(logged.Error(), ": other") {
		t.Errorf("logged %+v, want the undeclared-command failure, naming other", kept[0])
	}
}

func TestScrapersWhoseCommandsCannotBeReportedStopTheExporterAtStart(t *testing.T) {
	// A command declared twice would report its health twice, which the
	// registry rejects on every gather, and a scraper that declares no
	// command has none to fail when it strays, so building the runner
	// panics for either.
	tests := []struct {
		name     string
		scrapers []scraper
	}{
		{"two scrapers declaring one command", []scraper{sendOnly("first"), sendOnly("first")}},
		{"one scraper declaring a command twice", []scraper{fakeScraper{commands: []string{"first", "first"}}}},
		{"a scraper declaring no command", []scraper{fakeScraper{}}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			scrapers := testCase.scrapers

			// Act
			recovered := panicOf(func() {
				newRoundRunner(&collecttest.Kea{}, scrapers, logtest.QuietLogger, clocktest.Stopped)
			})

			// Assert
			if recovered == nil {
				t.Errorf("newRoundRunner accepted %s", testCase.name)
			}
		})
	}
}

func TestDescribeSendsTheRoundsOwnFamiliesThenEachScrapers(t *testing.T) {
	// The registry knows a family only once Describe sends it, so the round
	// sends its own and each scraper's, each once.

	// Arrange
	family := prometheus.NewDesc("scraper_family", "A scraper's family.", nil, nil)
	describing := fakeScraper{commands: []string{"first"}, families: []*prometheus.Desc{family}}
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
	inconsistent := fakeScraper{commands: []string{"first"}, families: []*prometheus.Desc{otherUp}}

	// Act
	recovered := panicOf(func() {
		newRoundRunner(&collecttest.Kea{}, []scraper{inconsistent}, logtest.QuietLogger, clocktest.Stopped)
	})

	// Assert
	if recovered == nil {
		t.Error("newRoundRunner accepted scrapers that describe kea_up two ways")
	}
}

func TestARoundRunsEachScraperOnceInOrder(t *testing.T) {
	// A round runs each scraper once, in order, so Kea gets each scraper's
	// command once, and nothing beside them: every extra command is load on
	// a daemon answering DHCP.

	// Arrange
	kea := &collecttest.Kea{}
	scrapers := []scraper{sendOnly("first"), sendOnly("second")}
	runner := newRoundRunner(kea, scrapers, logtest.QuietLogger, clocktest.Stopped)

	// Act
	promtest.CollectAll(runner.collectorFor(t.Context()))

	// Assert
	sent := kea.Commands()
	if want := []string{"first", "second"}; !slices.Equal(sent, want) {
		t.Errorf("Collect sent %v, want %v", sent, want)
	}
}

func TestAScraperReadsWhatOneBeforeItInTheRoundLeftInTheReadings(t *testing.T) {
	// Every scraper of a round gets the round's one readings, so what an
	// earlier scraper's replies said reaches a later one: the lease scraper
	// picks the active export's leases by the HA list status-get left
	// there. Were each handed readings of its own, the later one would read
	// nothing, and the active export would export no lease on any round.

	// Arrange
	writer := sendOnly("first")
	writer.readings = func(readings *roundReadings) {
		readings.haList = []relationship{{HAMode: haModeLoadBalancing}}
		readings.haListRead = true
	}
	var seen roundReadings
	reader := sendOnly("second")
	reader.readings = func(readings *roundReadings) { seen = *readings }
	runner := newRoundRunner(&collecttest.Kea{}, []scraper{writer, reader}, logtest.QuietLogger, clocktest.Stopped)

	// Act
	promtest.CollectAll(runner.collectorFor(t.Context()))

	// Assert
	if len(seen.haList) != 1 || seen.haList[0].HAMode != haModeLoadBalancing || !seen.haListRead {
		t.Errorf("the later scraper read %+v, want the load-balancing relationship the earlier one left, read", seen)
	}
}

func TestEachRoundStartsWithReadingsOfItsOwn(t *testing.T) {
	// What one round's replies said is that round's alone: a round whose
	// status-get fails must not pick its leases by the HA list an earlier
	// round read, which may be long out of date, and then export leases
	// its partner has taken over. The earlier scraper leaves an HA list in
	// the first round only; the later scraper reads it there, and reads
	// nothing in the second.

	// Arrange
	rounds := 0
	writer := sendOnly("first")
	writer.readings = func(readings *roundReadings) {
		rounds++
		if rounds == 1 {
			readings.haList = []relationship{{HAMode: haModeLoadBalancing}}
			readings.haListRead = true
		}
	}
	var seen []roundReadings
	reader := sendOnly("second")
	reader.readings = func(readings *roundReadings) { seen = append(seen, *readings) }
	runner := newRoundRunner(&collecttest.Kea{}, []scraper{writer, reader}, logtest.QuietLogger, clocktest.Stopped)
	promtest.CollectAll(runner.collectorFor(t.Context()))

	// Act
	promtest.CollectAll(runner.collectorFor(t.Context()))

	// Assert
	if len(seen) != 2 {
		t.Fatalf("the later scraper ran %d times, want once a round for 2 rounds", len(seen))
	}
	if !seen[0].haListRead || len(seen[0].haList) != 1 {
		t.Errorf("the first round's later scraper read %+v, want the relationship left that round, read", seen[0])
	}
	if seen[1].haListRead || seen[1].haList != nil {
		t.Errorf("the second round's later scraper read %+v, want nothing read", seen[1])
	}
}

func TestEveryScraperLogsToTheRunnersLogger(t *testing.T) {
	// The runner passes the logger it was built with to every scraper's
	// Scrape, so what a scraper logs goes where the runner's own records go.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	scrapers := []scraper{sendOnly("first"), sendOnly("second")}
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
	scrapers := []scraper{sendOnly("first"), sendOnly("second")}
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
			failing := sendOnly(testCase.failing)
			working := sendOnly(testCase.working)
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
			scrapers := []scraper{sendOnly("first"), sendOnly("second")}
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

// sendingRead is a pagedRead that sends command through kea on each of the
// calls it has left, or panics on its first call while panics is set, and
// counts its finishes and releases.
type sendingRead struct {
	kea      *collecttest.Kea
	command  string
	left     int
	panics   bool
	finished int
	released int
}

// readNext sends a call as sendingRead describes.
func (r *sendingRead) readNext(ctx context.Context) bool {
	if r.panics {
		panic("a read failed unexpectedly")
	}
	_, _ = r.kea.Call(ctx, r.command, nil)
	r.left--
	return r.left > 0
}

// finish counts a finish.
func (r *sendingRead) finish(chan<- prometheus.Metric) { r.finished++ }

// release counts a release.
func (r *sendingRead) release() { r.released++ }

func TestARoundRunsItsReadsAfterEveryScraperHasSentItsCommands(t *testing.T) {
	// The reads that can stop between calls take what time is left after
	// every scraper's commands, whatever the scraper's place in the round:
	// the base telemetry is sent first and never waits on a long read. Each
	// read then finishes once and gives up its slot.

	// Arrange
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{
		"first": json.RawMessage(`{}`), "second": json.RawMessage(`{}`), "page": json.RawMessage(`{}`),
	}}
	read := &sendingRead{kea: kea, command: "page", left: 2}
	runner := newRoundRunner(kea, []scraper{
		fakeScraper{commands: []string{"first"}, read: read},
		sendOnly("second"),
	}, logtest.QuietLogger, clocktest.Stopped)

	// Act
	gather(t, t.Context(), runner)

	// Assert
	if sent := kea.Commands(); !slices.Equal(sent, []string{"first", "second", "page", "page"}) {
		t.Errorf("the round sent %q, want first and second before the read's pages", sent)
	}
	if read.finished != 1 || read.released != 1 {
		t.Errorf("the read finished %d times and was released %d; want once each", read.finished, read.released)
	}
}

func TestEveryReadIsReleasedHoweverTheRoundEnds(t *testing.T) {
	// client_golang recovers a panic in a round, so the exporter goes on; a
	// read whose slot the panic left held would be held for good, and no
	// later round would read again, with no error.
	tests := []struct {
		name        string
		readPanics  bool
		laterPanics bool
	}{
		{"a read that panics", true, false},
		{"a scraper after the read's that panics", false, true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"first": json.RawMessage(`{}`)}}
			read := &sendingRead{kea: kea, command: "page", left: 1, panics: testCase.readPanics}
			later := fakeScraper{commands: []string{"second"}, script: func(context.Context, *outcomeRecorder) {
				if testCase.laterPanics {
					panic("a scraper failed unexpectedly")
				}
			}}
			runner := newRoundRunner(kea, []scraper{fakeScraper{commands: []string{"first"}, read: read}, later},
				logtest.QuietLogger, clocktest.Stopped)

			// Act
			_, err := runner.Gather(t.Context())

			// Assert
			if err == nil || read.released != 1 {
				t.Errorf("the round failed with %v and released the read %d times; want a recovered panic, released once",
					err, read.released)
			}
		})
	}
}
