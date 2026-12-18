package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for run.go: the process from command line to exit code.

// commandsPerScrape is the number of commands one round of the exporter's
// scrapers sends, counted on a healthy Kea.
func commandsPerScrape(t *testing.T) int {
	t.Helper()
	kea := collecttest.HealthyKea(t)
	if _, err := collect.NewRoundRunner(kea, logtest.QuietLogger, clocktest.Stopped).Gather(t.Context()); err != nil {
		t.Fatalf("gather a round of a healthy Kea: %v", err)
	}
	return len(kea.Commands())
}

// fakeProcess is a process with nothing real behind it, and what it records.
// It listens on listener, and the shutdown signal arrives on deliverSignal.
type fakeProcess struct {
	proc           process
	stdout, stderr bytes.Buffer
	listener       *fakeListener
	deliverSignal  context.CancelFunc

	listened []string
	signals  []os.Signal
	adopted  []*slog.Logger
	// releases counts the calls that released signal handling, and
	// logAtRelease is what stderr held at the first.
	releases     int
	logAtRelease string
}

// newFakeProcess returns a fakeProcess whose process reads files and env
// from the given maps.
func newFakeProcess(files map[string]string, env map[string]string) *fakeProcess {
	fake := &fakeProcess{listener: newFakeListener()}
	signalled, deliver := context.WithCancel(context.Background())
	fake.deliverSignal = deliver
	fake.proc = process{
		stdout:    &fake.stdout,
		stderr:    &fake.stderr,
		lookupEnv: envOf(env),
		readFile:  filesOf(files),
		listen: func(network, address string) (net.Listener, error) {
			fake.listened = append(fake.listened, network+" "+address)
			return fake.listener, nil
		},
		notifyContext: func(_ context.Context, signals ...os.Signal) (context.Context, context.CancelFunc) {
			fake.signals = signals
			return signalled, fake.releaseSignals
		},
		keaTransport:      keatest.StubTransport{Err: keatest.ErrNoKea},
		adoptLogger:       func(logger *slog.Logger) { fake.adopted = append(fake.adopted, logger) },
		build:             buildSource{readInfo: func() (*debug.BuildInfo, bool) { return nil, false }},
		now:               clocktest.Stopped,
		runtimeCollectors: []prometheus.Collector{runtimeProbe()},
	}
	return fake
}

// releaseSignals is the process's release of signal handling: it records the
// call and, the first time, what had been logged by then.
func (fake *fakeProcess) releaseSignals() {
	if fake.releases == 0 {
		fake.logAtRelease = fake.stderr.String()
	}
	fake.releases++
}

// assertExited fails the test unless the process exited with want, showing
// what it logged.
func (fake *fakeProcess) assertExited(t *testing.T, code, want int) {
	t.Helper()
	if code != want {
		t.Errorf("exit code = %d, want %d; stderr = %q", code, want, fake.stderr.String())
	}
}

// startRun runs the process in the background as name with args, and returns
// where its exit code arrives. The shutdown signal is delivered at cleanup at
// the latest, so a run that serves when it should not fails its test rather
// than hanging the suite.
func startRun(t *testing.T, fake *fakeProcess, name string, args ...string) <-chan int {
	t.Helper()
	exited := make(chan int, 1)
	go func() { exited <- run(name, args, fake.proc) }()
	t.Cleanup(fake.deliverSignal)
	return exited
}

// runToExit runs the process as kea-prom-exporter with args and returns its
// exit code, failing the test if it does not exit.
func runToExit(t *testing.T, fake *fakeProcess, args ...string) int {
	t.Helper()
	return receive(t, startRun(t, fake, "kea-prom-exporter", args...), "run to exit")
}

// logRecord is a JSON log record's level, message, and the attributes the
// process's own records carry.
type logRecord struct {
	Level, Msg, Err, Addr string
	Grace                 time.Duration
}

// hasRecord reports whether any of records is at level with message msg.
func hasRecord(records []logRecord, level, msg string) bool {
	return slices.ContainsFunc(records, func(record logRecord) bool { return record.Level == level && record.Msg == msg })
}

// jsonLogRecords decodes each line of stderr as a JSON log record, failing
// the test on a line that is not one. Empty stderr holds no records.
func jsonLogRecords(t *testing.T, stderr string) []logRecord {
	t.Helper()
	var records []logRecord
	for line := range strings.Lines(stderr) {
		var record logRecord
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line %q is not JSON: %v", line, err)
		}
		records = append(records, record)
	}
	return records
}

// scrapeMetrics sends GET /metrics over conn and returns the body of a 200.
func scrapeMetrics(t *testing.T, conn net.Conn) string {
	t.Helper()
	return scrapeMetricsWithHeader(t, conn, http.Header{})
}

// scrapeMetricsWithHeader sends GET /metrics with header over conn and
// returns the body of a 200.
func scrapeMetricsWithHeader(t *testing.T, conn net.Conn, header http.Header) string {
	t.Helper()
	body, err := fetchMetrics(conn, header)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// fetchMetrics sends GET /metrics with header over conn and returns the body
// of a 200, or why there is none. It fails no test, so a goroutine of a test
// may call it.
func fetchMetrics(conn net.Conn, header http.Header) (string, error) {
	if err := conn.SetDeadline(time.Now().Add(testWait)); err != nil {
		return "", fmt.Errorf("set deadline: %w", err)
	}
	req, err := http.NewRequest(http.MethodGet, "http://exporter/metrics", nil)
	if err != nil {
		return "", fmt.Errorf("new request: %w", err)
	}
	req.Header = header
	req.Close = true
	if err := req.Write(conn); err != nil {
		return "", fmt.Errorf("write request: %w", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("/metrics = %d %q, want 200", resp.StatusCode, body)
	}
	return string(body), nil
}

func TestExitCodesAreTheConventionalOnes(t *testing.T) {
	// Supervisors read only the exit code: Docker and systemd restart on a
	// non-zero one, and 2 is what Go's flag package and shell tools use for a
	// command line they cannot make sense of.

	// Arrange
	codes := []struct {
		name      string
		got, want int
	}{
		{"exitOK", exitOK, 0},
		{"exitFailure", exitFailure, 1},
		{"exitUsage", exitUsage, 2},
	}

	// Act + Assert
	for _, code := range codes {
		if code.got != code.want {
			t.Errorf("%s = %d, want %d", code.name, code.got, code.want)
		}
	}
}

func TestRunServesUntilASignalAndExitsCleanly(t *testing.T) {
	// The ordinary life of the process: listen where --listen says and log
	// the address actually bound, serve, and on SIGINT or SIGTERM release the
	// signals, so a second one kills the process, then shut down within a
	// grace long enough for a scrape at --kea-timeout's limit and the time to
	// write it out, and exit 0.

	// Arrange
	fake := newFakeProcess(nil, nil)
	fake.deliverSignal()
	wantLogged := []logRecord{
		{Level: "INFO", Msg: "listening", Addr: "127.0.0.1:9547"},
		{Level: "INFO", Msg: "shutting down", Grace: 3*time.Second + writeMargin},
	}
	wantListened := []string{"tcp :9999"}
	wantSignals := []os.Signal{os.Interrupt, syscall.SIGTERM}

	// Act
	code := runToExit(t, fake, "--listen=:9999", "--kea-timeout=3s", "--log-format=json")

	// Assert
	fake.assertExited(t, code, exitOK)
	if !slices.Equal(fake.listened, wantListened) {
		t.Errorf("listened on %v, want %v", fake.listened, wantListened)
	}
	if !slices.Equal(fake.signals, wantSignals) {
		t.Errorf("shutdown signals = %v, want SIGINT and SIGTERM", fake.signals)
	}
	if fake.releases == 0 || hasRecord(jsonLogRecords(t, fake.logAtRelease), "INFO", "shutting down") {
		t.Errorf("signal handling released %d times, first with stderr %q; want it released before shutting down",
			fake.releases, fake.logAtRelease)
	}
	if logged := jsonLogRecords(t, fake.stderr.String()); !slices.Equal(logged, wantLogged) {
		t.Errorf("logged %+v, want %+v", logged, wantLogged)
	}
	if fake.stdout.Len() != 0 {
		t.Errorf("stdout = %q, want nothing; logs belong on stderr", fake.stdout.String())
	}
}

func TestRunServesMetricsFromTheConfiguredKea(t *testing.T) {
	// A scrape of /metrics asks the Kea that --kea-url names, through the
	// process's transport, reports the build the binary was stamped with,
	// times itself by the process's clock, and logs a failed command on the
	// process's logger. The process keeps serving until a signal arrives.

	// Arrange: every request to Kea takes one second of the process's clock.
	fake := newFakeProcess(nil, nil)
	fake.proc.build.readInfo = sentinelBuildInfo
	clock := &clocktest.Clock{}
	fake.proc.now = clock.Now
	var hosts []string
	fake.proc.keaTransport = keatest.StubTransport{Err: keatest.ErrNoKea, Observe: func(req *http.Request) {
		hosts = append(hosts, req.URL.Host)
		clock.Advance(time.Second)
	}}
	exited := startRun(t, fake, "kea-prom-exporter", "--kea-url=http://kea.test:8001/", "--log-format=json")

	// Act
	body := scrapeMetrics(t, fake.listener.dial(t))
	// A second scrape fails the test if run stopped serving after the first.
	scrapeMetrics(t, fake.listener.dial(t))
	fake.deliverSignal()
	code := receive(t, exited, "run to exit")

	// Assert
	fake.assertExited(t, code, exitOK)
	families := slices.Collect(maps.Values(exposed(t, body)))
	samples := map[string]float64{
		"kea_up":                      promtest.SumOf(families, "kea_up"),
		"kea_scrape_duration_seconds": promtest.SumOf(families, "kea_scrape_duration_seconds"),
		"runtime_probe":               promtest.SumOf(families, "runtime_probe"),
		"build info of the revision":  promtest.ValuesByLabel(families, "kea_exporter_build_info", "revision")["abc123"],
		"build info of the Go":        promtest.ValuesByLabel(families, "kea_exporter_build_info", "goversion")["go0.0.0-sentinel"],
	}
	want := map[string]float64{
		"kea_up":                      0,
		"kea_scrape_duration_seconds": float64(commandsPerScrape(t)),
		"runtime_probe":               1,
		"build info of the revision":  1,
		"build info of the Go":        1,
	}
	if !maps.Equal(samples, want) {
		t.Errorf("/metrics = %v, want %v", samples, want)
	}
	if want := slices.Repeat([]string{"kea.test:8001"}, 2*commandsPerScrape(t)); !slices.Equal(hosts, want) {
		t.Errorf("commands sent to %q, want %q", hosts, want)
	}
	failed := func(record logRecord) bool {
		return record.Level == "ERROR" && record.Msg == "control command failed" &&
			strings.Contains(record.Err, keatest.ErrNoKea.Error())
	}
	if logged := jsonLogRecords(t, fake.stderr.String()); !slices.ContainsFunc(logged, failed) {
		t.Errorf("logged %+v, want a failed command through the process's transport", logged)
	}
}

func TestRunReportsAHungKeaDownWithinTheScrapesLimit(t *testing.T) {
	// A Kea that never answers is the failure kea_up exists to report: the
	// scrape is answered, 200 with kea_up 0, not with nothing. That the
	// answer comes within the scrape's limit is pinned without a real clock:
	// the handler gathers under the limit (scrape_handler_test.go) and a
	// round ends short of it (internal/collect/gather_test.go).

	// Arrange
	fake := newFakeProcess(nil, nil)
	fake.proc.keaTransport = keatest.HungControlSocket()
	exited := startRun(t, fake, "kea-prom-exporter", "--scrape-timeout-offset=0")
	header := http.Header{}
	header.Set(scrapeTimeoutHeader, "0.5")

	// Act
	body := scrapeMetricsWithHeader(t, fake.listener.dial(t), header)
	fake.deliverSignal()
	receive(t, exited, "run to exit")

	// Assert
	if up, ok := keaUp(t, body); !ok || up != 0 {
		t.Errorf("kea_up = %v (present %v), want 0", up, ok)
	}
}

// fetched is what one fetchMetrics returned.
type fetched struct {
	body string
	err  error
}

func TestRunGivesEachOverlappingScrapeARoundOfItsOwn(t *testing.T) {
	// Each scrape runs a round under its own limit, as each scrape of
	// node_exporter and mysqld_exporter does, so two at once are two rounds
	// in flight together, never one waiting on or sharing the other's.

	// Arrange
	fake := newFakeProcess(nil, nil)
	perScrape := commandsPerScrape(t)
	arrived := make(chan struct{}, 2*perScrape)
	release := make(chan struct{})
	healthy := keatest.HealthyControlSocket(t)
	fake.proc.keaTransport = keatest.ControlSocket{Replies: healthy.Replies, Observe: func(req *http.Request) {
		arrived <- struct{}{}
		select {
		case <-release:
		case <-req.Context().Done():
		}
	}}
	exited := startRun(t, fake, "kea-prom-exporter")
	results := make(chan fetched, 2)

	// Act
	for range 2 {
		conn := fake.listener.dial(t)
		go func() {
			body, err := fetchMetrics(conn, http.Header{})
			results <- fetched{body, err}
		}()
	}
	receive(t, arrived, "the first scrape's first command")
	receive(t, arrived, "the second scrape's first command")
	close(release)
	first, second := receive(t, results, "the first scrape"), receive(t, results, "the second scrape")
	fake.deliverSignal()
	receive(t, exited, "run to exit")

	// Assert
	for _, result := range []fetched{first, second} {
		if result.err != nil {
			t.Fatalf("scrape: %v", result.err)
		}
		if up, ok := keaUp(t, result.body); !ok || up != 1 {
			t.Errorf("kea_up = %v (present %v), want its own round's 1", up, ok)
		}
	}
	if sent := 2 + len(arrived); sent != 2*perScrape {
		t.Errorf("Kea was sent %d commands for two overlapping scrapes, want a round each, %d", sent, 2*perScrape)
	}
}

func TestRunTakesTheOffsetOffThePrometheusTimeout(t *testing.T) {
	// A scrape that carries Prometheus's timeout reaches Kea under that
	// timeout less --scrape-timeout-offset, and the round's own short margin.

	// Arrange
	fake := newFakeProcess(nil, nil)
	remaining := make(chan time.Duration, commandsPerScrape(t))
	fake.proc.keaTransport = keatest.StubTransport{Err: keatest.ErrNoKea, Observe: func(req *http.Request) {
		deadline, _ := req.Context().Deadline()
		remaining <- time.Until(deadline)
	}}
	exited := startRun(t, fake, "kea-prom-exporter", "--kea-timeout=1m", "--scrape-timeout-offset=5s")
	header := http.Header{}
	header.Set(scrapeTimeoutHeader, "30")

	// Act
	scrapeMetricsWithHeader(t, fake.listener.dial(t), header)
	fake.deliverSignal()
	receive(t, exited, "run to exit")
	first := receive(t, remaining, "a command to reach Kea")

	// Assert
	limit := 25 * time.Second
	if first > limit || first < limit-testWait {
		t.Errorf("a command reached Kea with %v left, want just under %v", first, limit)
	}
}

func TestRunSendsKeaTheCredentialsItIsGiven(t *testing.T) {
	// The credentials authenticate every command sent to Kea, from whichever
	// of the documented sources supplies them: the file, read through the
	// process, the inline flag, the environment, or the URL, whose
	// credentials never reach the transport inside the URL. A credential
	// lost between the configuration and the client is a 401 on every
	// scrape. Which source wins is TestTheCredentialsComeFromTheSourceThatWins.
	tests := []struct {
		name  string
		args  []string
		files map[string]string
		env   map[string]string
		want  string
	}{
		{
			name:  "password file",
			args:  []string{"--kea-user=exporter", "--kea-password-file=/run/secrets/kea"},
			files: map[string]string{"/run/secrets/kea": "kea-password\n"},
			want:  "exporter:kea-password",
		},
		{name: "inline flag", args: []string{"--kea-user=exporter", "--kea-password=kea-password"}, want: "exporter:kea-password"},
		{name: "environment", args: []string{"--kea-user=exporter"}, env: map[string]string{"KEA_PASSWORD": "kea-password"}, want: "exporter:kea-password"},
		{name: "the URL", args: []string{"--kea-url=http://admin:p%40ss@kea.test:8001/"}, want: "admin:p@ss"},
		{
			name: "--kea-user over the URL's pair",
			args: []string{"--kea-url=http://admin:" + sentinelPassword + "@kea.test:8001/", "--kea-user=exporter", "--kea-password=kea-password"},
			want: "exporter:kea-password",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			fake := newFakeProcess(testCase.files, testCase.env)
			var credentials []string
			var userinfo []*url.Userinfo
			fake.proc.keaTransport = keatest.StubTransport{
				Err: keatest.ErrNoKea,
				Observe: func(req *http.Request) {
					user, password, _ := req.BasicAuth()
					credentials = append(credentials, user+":"+password)
					userinfo = append(userinfo, req.URL.User)
				},
			}
			want := slices.Repeat([]string{testCase.want}, commandsPerScrape(t))
			exited := startRun(t, fake, "kea-prom-exporter", testCase.args...)

			// Act
			scrapeMetrics(t, fake.listener.dial(t))
			fake.deliverSignal()
			code := receive(t, exited, "run to exit")

			// Assert
			fake.assertExited(t, code, exitOK)
			if !slices.Equal(credentials, want) {
				t.Errorf("credentials sent = %q, want %q", credentials, want)
			}
			if slices.ContainsFunc(userinfo, func(info *url.Userinfo) bool { return info != nil }) {
				t.Error("a request's URL still holds the credentials")
			}
			if holdsSecret(fake.stderr.String()) || strings.Contains(fake.stderr.String(), "p@ss") {
				t.Errorf("stderr = %q, want no credential in it", fake.stderr.String())
			}
		})
	}
}

func TestRunLogsInTheConfiguredFormat(t *testing.T) {
	// JSON logs are how a deployment feeds a collector that parses them, so
	// every line must be JSON, whether the flag or, as in a container, the
	// environment asks for it.
	tests := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{name: "flag", args: []string{"--log-format=json"}},
		{name: "environment", env: map[string]string{"LOG_FORMAT": "json"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			fake := newFakeProcess(nil, testCase.env)
			fake.deliverSignal()

			// Act
			code := runToExit(t, fake, testCase.args...)

			// Assert
			fake.assertExited(t, code, exitOK)
			if records := jsonLogRecords(t, fake.stderr.String()); len(records) < 2 {
				t.Errorf("stderr = %q, want the listening and shutdown lines", fake.stderr.String())
			}
		})
	}
}

func TestRunMakesTheConfiguredLoggerTheProcessWideOne(t *testing.T) {
	// net/http's client writes some errors to the log package rather than to
	// any logger it is given. Adopting the configured logger process-wide
	// routes those through it too, so they keep the configured format and
	// level instead of breaking a JSON log stream with a plain-text line.

	// Arrange
	fake := newFakeProcess(nil, nil)
	fake.deliverSignal()
	const probe = "adopted logger probe"

	// Act
	code := runToExit(t, fake, "--log-format=json", "--log-level=warn")
	if code != exitOK || len(fake.adopted) != 1 {
		t.Fatalf("exit %d with %d adopted loggers, want %d and the configured one once; stderr = %q",
			code, len(fake.adopted), exitOK, fake.stderr.String())
	}
	fake.stderr.Reset()
	fake.adopted[0].Info("below the configured level")
	fake.adopted[0].Warn(probe)

	// Assert
	records := jsonLogRecords(t, fake.stderr.String())
	if len(records) != 1 || records[0].Msg != probe {
		t.Errorf("adopted logger wrote %q, want only the warning, as JSON on stderr", fake.stderr.String())
	}
}

func TestRunLogsAtTheConfiguredLevel(t *testing.T) {
	// The level filters what the process says, whether the flag or, as in a
	// container, the environment sets it: at error, the info lines about
	// listening and shutting down are not written.
	tests := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{name: "flag", args: []string{"--log-level=error"}},
		{name: "environment", env: map[string]string{"LOG_LEVEL": "error"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			fake := newFakeProcess(nil, testCase.env)
			fake.deliverSignal()

			// Act
			code := runToExit(t, fake, testCase.args...)

			// Assert
			fake.assertExited(t, code, exitOK)
			if fake.stderr.Len() != 0 {
				t.Errorf("stderr = %q, want nothing below error at --log-level=error", fake.stderr.String())
			}
		})
	}
}

func TestRunPrintsTheVersionItWasBuiltWith(t *testing.T) {
	// --version is what a bug report quotes. It goes to stdout, where a script
	// can read it. The version and revision are the ones injected at build
	// time, which the image build relies on, and the Go version comes from
	// the build info Go stamped into the binary.

	// Arrange
	fake := newFakeProcess(nil, nil)
	fake.proc.build = buildSource{version: "1.2.3", revision: "def456", readInfo: sentinelBuildInfo}
	const want = "kea-prom-exporter 1.2.3 (revision def456, go0.0.0-sentinel)\n"

	// Act
	code := runToExit(t, fake, "--version")

	// Assert
	fake.assertExited(t, code, exitOK)
	if fake.stdout.String() != want {
		t.Errorf("stdout = %q, want %q", fake.stdout.String(), want)
	}
	if fake.stderr.Len() != 0 || fake.listened != nil {
		t.Errorf("--version logged %q or listened on %v; it must only print", fake.stderr.String(), fake.listened)
	}
}

func TestRunReportsConfigurationProblemsAndCarriesOn(t *testing.T) {
	// A bad environment value or log setting falls back to its default
	// rather than refusing to start, but each one is reported, on the
	// configured logger, so nobody is left wondering why a setting did nothing.

	// Arrange: JSON, so a warning written by any logger other than the
	// configured one would not decode.
	fake := newFakeProcess(nil, map[string]string{"KEA_TIMEOUT": "twelve", "LOG_FORMAT": "json"})
	fake.deliverSignal()
	badSettings := []string{"KEA_TIMEOUT", "--log-level"}

	// Act
	code := runToExit(t, fake, "--log-level=warning")

	// Assert
	fake.assertExited(t, code, exitOK)
	var problems []string
	for _, record := range jsonLogRecords(t, fake.stderr.String()) {
		if record.Level == "WARN" && record.Msg == "configuration problem" {
			problems = append(problems, record.Err)
		}
	}
	if len(problems) != len(badSettings) {
		t.Errorf("configuration problems = %q, want one for each bad setting", problems)
	}
	for _, setting := range badSettings {
		if !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, setting) }) {
			t.Errorf("configuration problems = %q, want the problem with %s named", problems, setting)
		}
	}
}

func TestRunRefusesToStartWithoutWhatItNeeds(t *testing.T) {
	// A password that cannot be read, a Kea URL that does not parse, settings
	// the exporter cannot run with, an address it cannot bind and a server
	// that fails each stop the process with exit 1 and say why, the cause
	// included, rather than serving something broken. Nothing claims to be
	// listening when the bind failed.
	// Signal handling is taken before the bind, so a SIGTERM once anything
	// can connect shuts down gracefully, and it is released however the
	// process then ends.
	tests := []struct {
		name        string
		args        []string
		adjust      func(*fakeProcess)
		wantLog     string
		wantCause   string
		served      bool
		tookSignals bool
	}{
		{
			name:      "unreadable password file",
			args:      []string{"--kea-password-file=/run/secrets/absent"},
			wantLog:   "invalid configuration",
			wantCause: "read --kea-password-file: file does not exist",
		},
		{
			name:      "a Kea URL that does not parse",
			args:      []string{"--kea-url=://no-scheme"},
			wantLog:   "invalid configuration",
			wantCause: errKeaURLUnparsable.Error(),
		},
		{
			name:      "a user without a password",
			args:      []string{"--kea-user=exporter"},
			wantLog:   "invalid configuration",
			wantCause: errUserWithoutPassword.Error(),
		},
		{
			name: "an address already in use",
			args: []string{"--listen=:9999"},
			adjust: func(fake *fakeProcess) {
				fake.proc.listen = func(network, address string) (net.Listener, error) {
					return nil, &net.OpError{Op: "listen", Net: network, Err: os.NewSyscallError("bind", syscall.EADDRINUSE)}
				}
			},
			wantLog:     "could not listen",
			wantCause:   "--listen: bind: address already in use",
			tookSignals: true,
		},
		{
			name: "an address that is not one",
			args: []string{"--listen=" + sentinelPassword},
			adjust: func(fake *fakeProcess) {
				fake.proc.listen = net.Listen
			},
			wantLog:     "could not listen",
			wantCause:   errListenAddress.Error(),
			tookSignals: true,
		},
		{
			name: "a server that fails",
			adjust: func(fake *fakeProcess) {
				fake.listener.acceptErr = errAcceptFailed
			},
			wantLog:     "http server failed",
			wantCause:   errAcceptFailed.Error(),
			served:      true,
			tookSignals: true,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			fake := newFakeProcess(nil, nil)
			if testCase.adjust != nil {
				testCase.adjust(fake)
			}

			// Act
			code := runToExit(t, fake, slices.Concat(testCase.args, []string{"--log-format=json"})...)

			// Assert
			fake.assertExited(t, code, exitFailure)
			logged := jsonLogRecords(t, fake.stderr.String())
			refusal := func(record logRecord) bool {
				return record.Level == "ERROR" && record.Msg == testCase.wantLog &&
					strings.Contains(record.Err, testCase.wantCause) && record.Addr == ""
			}
			if !slices.ContainsFunc(logged, refusal) {
				t.Errorf("logged %+v, want an error saying %q with the cause %q and no address",
					logged, testCase.wantLog, testCase.wantCause)
			}
			if holdsSecret(fake.stderr.String()) || strings.Contains(fake.stderr.String(), "9999") {
				t.Errorf("stderr = %q, want no value of a setting in it", fake.stderr.String())
			}
			if listening := hasRecord(logged, "INFO", "listening"); listening != testCase.served {
				t.Errorf("listening logged = %v, want %v; logged %+v", listening, testCase.served, logged)
			}
			if took := fake.signals != nil; took != testCase.tookSignals {
				t.Errorf("signal handling taken = %v, want %v", took, testCase.tookSignals)
			}
			if released := fake.releases > 0; released != testCase.tookSignals {
				t.Errorf("signal handling released = %v, want %v", released, testCase.tookSignals)
			}
		})
	}
}

func TestRunGivesAZeroKeaTimeoutTheDefaultShutdownGrace(t *testing.T) {
	// --kea-timeout=0 means the default longest scrape, not none: the
	// process hands the server the limit a scrape really gets, so a shutdown
	// still waits for the longest one.

	// Arrange
	fake := newFakeProcess(nil, nil)
	fake.deliverSignal()
	want := defaultScrapeTimeout + writeMargin

	// Act
	code := runToExit(t, fake, "--kea-timeout=0", "--log-format=json")

	// Assert
	fake.assertExited(t, code, exitOK)
	shutdown := func(record logRecord) bool { return record.Msg == "shutting down" && record.Grace == want }
	if logged := jsonLogRecords(t, fake.stderr.String()); !slices.ContainsFunc(logged, shutdown) {
		t.Errorf("logged %+v, want shutting down with a grace of %v", logged, want)
	}
}

func TestTheRegistryHoldsTheCollectorsItIsGiven(t *testing.T) {
	// The registry holds the exporter's own metrics, which /metrics shows
	// beside every round. A collector left out of it is a whole family of
	// metrics that silently stops existing. Registering a second copy of each
	// is refused exactly when the first is there, and only describes the
	// collectors, so nothing is collected.

	// Arrange
	copies := []struct {
		name      string
		collector prometheus.Collector
	}{
		{"build info", buildInfoGauge(testBuild)},
		{"runtime", runtimeProbe()},
	}

	// Act
	reg := newRegistry(buildInfoGauge(testBuild), runtimeProbe())

	// Assert
	for _, second := range copies {
		assertAlreadyRegistered(t, reg, second.name, second.collector)
	}
}

func TestRunRefusesAListenAddressFromTheEnvironmentWithoutQuotingIt(t *testing.T) {
	// LISTEN is set where a password may be pasted by mistake, so an address
	// the system cannot use is refused by naming the setting, never its
	// value.

	// Arrange
	fake := newFakeProcess(nil, map[string]string{"LISTEN": sentinelPassword})
	fake.proc.listen = net.Listen

	// Act
	code := runToExit(t, fake, "--log-format=json")

	// Assert
	fake.assertExited(t, code, exitFailure)
	refusal := func(record logRecord) bool {
		return record.Msg == "could not listen" && record.Err == errListenAddress.Error()
	}
	if !slices.ContainsFunc(jsonLogRecords(t, fake.stderr.String()), refusal) || holdsSecret(fake.stderr.String()) {
		t.Errorf("stderr = %q, want %q and no value", fake.stderr.String(), errListenAddress)
	}
}

// secretRefusals are command lines the exporter refuses to start with, each
// holding sentinelPassword as a secret or its location, with the record that
// refuses each and the fixed error it logs.
var secretRefusals = []struct {
	name, message, err string
	args               []string
}{
	{
		name:    "a password in a Kea URL that does not parse",
		args:    []string{"--kea-url=http://admin:" + sentinelPassword + "%zz@127.0.0.1:1/"},
		message: "invalid configuration",
		err:     errKeaURLUnparsable.Error(),
	},
	{
		name:    "credentials read as a scheme and an opaque part",
		args:    []string{"--kea-url=exporter:" + sentinelPassword + "@kea.test:8001"},
		message: "invalid configuration",
		err:     errKeaURLNotHTTP.Error(),
	},
	{
		name:    "an opaque URL with credentials",
		args:    []string{"--kea-url=http:admin:" + sentinelPassword + "@kea.test"},
		message: "invalid configuration",
		err:     errKeaURLNotHTTP.Error(),
	},
	{
		name:    "a password pasted where the URL belongs",
		args:    []string{"--kea-url=" + sentinelPassword},
		message: "invalid configuration",
		err:     errKeaURLNotHTTP.Error(),
	},
	{
		name:    "the URL's credentials when nothing else is wrong with it",
		args:    []string{"--kea-url=http://admin:" + sentinelPassword + "@kea.test:8001/", "--kea-service=dhcp6"},
		message: "invalid configuration",
		err:     "unsupported --kea-service; only dhcp4 is implemented",
	},
	{
		name:    "a password pasted where the service belongs",
		args:    []string{"--kea-service=" + sentinelPassword},
		message: "invalid configuration",
		err:     "unsupported --kea-service; only dhcp4 is implemented",
	},
	{
		name:    "a password in the URL without a user",
		args:    []string{"--kea-url=http://:" + sentinelPassword + "@127.0.0.1:1/"},
		message: "invalid configuration",
		err:     errKeaURLPasswordWithoutUser.Error(),
	},
	{
		name:    "--kea-user, which does not take the URL's password",
		args:    []string{"--kea-url=http://admin:" + sentinelPassword + "@kea.test:8001/", "--kea-user=exporter"},
		message: "invalid configuration",
		err:     errUserWithoutPassword.Error(),
	},
	{
		name:    "the path of a missing password file",
		args:    []string{"--kea-password-file=/nonexistent/" + sentinelPassword},
		message: "invalid configuration",
		err:     "read --kea-password-file: file does not exist",
	},
	{
		name:    "the password where its file's path belongs",
		args:    []string{"--kea-password-file=" + sentinelPassword},
		message: "invalid configuration",
		err:     "read --kea-password-file: file does not exist",
	},
}

func TestRunExporterLogsNoSecretWhenItRefusesToStart(t *testing.T) {
	// A Kea URL may hold a password, and a password file's path locates the
	// secret, or is the password when someone puts it there by mistake.
	// Refusing either, the exporter logs a fixed error that names the flag,
	// and no record holds the secret, its token or its location.
	for _, testCase := range secretRefusals {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange: the shutdown signal is already delivered, so a run that
			// serves instead of refusing ends rather than hanging the suite.
			fake := newFakeProcess(nil, nil)
			fake.deliverSignal()
			_, opts := parsedOptions(t, testCase.args...)
			logger, records := logtest.CapturingLogger(slog.LevelDebug)

			// Act
			code := runExporter(opts, fake.proc, logger, testBuild)

			// Assert
			fake.assertExited(t, code, exitFailure)
			if logged := records.Values(testCase.message, "err"); !slices.Equal(logged, []string{testCase.err}) {
				t.Errorf("%q logged with err %q, want %q", testCase.message, logged, testCase.err)
			}
			for _, record := range records.All() {
				for key, value := range record.Attrs {
					if holdsSecret(value.String()) {
						t.Errorf("record %q holds the secret in %s: %s", record.Message, key, value)
					}
				}
			}
		})
	}
}

func TestRunLogsNoSecretWhenAScrapeFails(t *testing.T) {
	// A failed command is logged on every scrape, so whatever it says must
	// hold no credential: not a password a mistyped URL carries in its path,
	// and not the Authorization header an upstream echoes back, whether the
	// credentials came from the flags or from the URL.
	type scrape struct {
		name      string
		args      []string
		transport http.RoundTripper
	}
	tests := []scrape{{
		name:      "a password in the URL's path",
		args:      []string{"--kea-url=http://admin:1234/" + sentinelPassword + "@kea.test:1/"},
		transport: keatest.StubTransport{Err: keatest.ErrNoKea},
	}}
	credentials := []struct {
		source string
		args   []string
	}{
		{"flag", []string{"--kea-user=exporter", "--kea-password=" + sentinelPassword}},
		{"URL", []string{"--kea-url=http://admin:" + sentinelPassword + "@kea.test:8001/"}},
		{"sentinel user", []string{"--kea-url=http://" + sentinelPassword + ":" + sentinelPassword + "@kea.test:8001/"}},
	}
	for _, credential := range credentials {
		for _, status := range []int{http.StatusUnauthorized, http.StatusOK} {
			for _, echo := range keatest.Echoes() {
				tests = append(tests, scrape{
					name:      fmt.Sprintf("%s credentials echoed %s under %d", credential.source, echo, status),
					args:      credential.args,
					transport: keatest.EchoingTransport{Status: status, Echo: echo},
				})
			}
		}
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			fake := newFakeProcess(nil, nil)
			fake.proc.keaTransport = testCase.transport
			exited := startRun(t, fake, "kea-prom-exporter", append(testCase.args, "--log-format=json")...)

			// Act
			scrapeMetrics(t, fake.listener.dial(t))
			fake.deliverSignal()
			code := receive(t, exited, "run to exit")

			// Assert
			fake.assertExited(t, code, exitOK)
			if !hasRecord(jsonLogRecords(t, fake.stderr.String()), "ERROR", "control command failed") {
				t.Errorf("stderr = %q, want the failed commands logged", fake.stderr.String())
			}
			if holdsSecret(fake.stderr.String()) {
				t.Errorf("stderr = %q, want no credential in it", fake.stderr.String())
			}
		})
	}
}

func TestRunWritesNoSecretToStderr(t *testing.T) {
	// Whatever writes to stderr, in either log format, before the logger
	// exists or after, the secrets a refused command line holds stay out of
	// it: a log collector keeps everything the process writes there.
	type commandLine struct {
		name string
		args []string
	}
	commandLines := []commandLine{
		{"a password split from its flag", []string{"--kea-password=", sentinelPassword}},
		{"a password where a flag belongs", []string{"--kea-password=abc", "-" + sentinelPassword}},
		{"a password as a value the flag refuses", []string{"--kea-timeout=" + sentinelPassword}},
	}
	for _, refusal := range secretRefusals {
		commandLines = append(commandLines, commandLine{refusal.name, refusal.args})
	}
	for _, format := range []string{"text", "json"} {
		for _, testCase := range commandLines {
			t.Run(format+"/"+testCase.name, func(t *testing.T) {
				// Arrange
				fake := newFakeProcess(nil, nil)
				args := append([]string{"--log-format=" + format}, testCase.args...)

				// Act
				code := runToExit(t, fake, args...)

				// Assert
				if code == exitOK {
					t.Errorf("exit code = %d, want a refusal", code)
				}
				if holdsSecret(fake.stderr.String()) {
					t.Errorf("stderr = %q, want no secret in it", fake.stderr.String())
				}
			})
		}
	}
}

func TestRunWarnsOfABadSettingWithoutQuotingIt(t *testing.T) {
	// A setting the exporter cannot use falls back to its default with a
	// warning, and a password pasted into the wrong variable or flag must
	// not be logged by it: the warning names the setting and what it
	// accepts, never the value.
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{name: "KEA_TIMEOUT", env: map[string]string{"KEA_TIMEOUT": sentinelPassword}, want: "KEA_TIMEOUT is not a valid --kea-timeout, keeping 10s"},
		{
			name: "LOG_LEVEL",
			env:  map[string]string{"LOG_LEVEL": sentinelPassword},
			want: "unrecognised --log-level, using info; valid values are debug, info, warn, error",
		},
		{
			name: "--log-format",
			args: []string{"--log-format=" + sentinelPassword},
			want: "unrecognised --log-format, using text; valid values are text and json",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			fake := newFakeProcess(nil, testCase.env)
			fake.deliverSignal()

			// Act
			code := runToExit(t, fake, testCase.args...)

			// Assert
			fake.assertExited(t, code, exitOK)
			if !strings.Contains(fake.stderr.String(), testCase.want) {
				t.Errorf("stderr = %q, want the warning %q", fake.stderr.String(), testCase.want)
			}
			if holdsSecret(fake.stderr.String()) {
				t.Errorf("stderr = %q, want no secret in it", fake.stderr.String())
			}
		})
	}
}
