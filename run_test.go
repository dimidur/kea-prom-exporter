package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for run.go: the process from command line to exit code.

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
	if err := conn.SetDeadline(time.Now().Add(testWait)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	req, err := http.NewRequest(http.MethodGet, "http://exporter/metrics", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Close = true
	if err := req.Write(conn); err != nil {
		t.Fatalf("write request: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/metrics = %d %q, want 200", resp.StatusCode, body)
	}
	return string(body)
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
	// grace long enough for the slowest scrape --kea-timeout allows, and exit
	// 0.

	// Arrange
	fake := newFakeProcess(nil, nil)
	fake.deliverSignal()
	wantLogged := []logRecord{
		{Level: "INFO", Msg: "listening", Addr: "127.0.0.1:9547"},
		{Level: "INFO", Msg: "shutting down", Grace: 7 * time.Second},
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
	fake.proc.keaTransport = keatest.StubTransport{Err: keatest.ErrNoKea, Observe: func(*http.Request) { clock.Advance(time.Second) }}
	wantMetrics := []string{
		"kea_up 0", `revision="abc123"`, `goversion="go0.0.0-sentinel"`,
		fmt.Sprintf("kea_scrape_duration_seconds %d", len(round)),
		runtimeProbeSample,
	}
	exited := startRun(t, fake, "kea-prom-exporter", "--kea-url=http://kea.test:8001/", "--log-format=json")

	// Act
	body := scrapeMetrics(t, fake.listener.dial(t))
	// A second scrape fails the test if run stopped serving after the first.
	scrapeMetrics(t, fake.listener.dial(t))
	fake.deliverSignal()
	code := receive(t, exited, "run to exit")

	// Assert
	fake.assertExited(t, code, exitOK)
	for _, want := range wantMetrics {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics = %q, want %s", body, want)
		}
	}
	failed := func(record logRecord) bool {
		return record.Level == "ERROR" && record.Msg == "control command failed" &&
			strings.Contains(record.Err, "kea.test:8001") && strings.Contains(record.Err, keatest.ErrNoKea.Error())
	}
	if logged := jsonLogRecords(t, fake.stderr.String()); !slices.ContainsFunc(logged, failed) {
		t.Errorf("logged %+v, want a failed command from the configured Kea through the process's transport", logged)
	}
}

func TestRunSendsKeaTheCredentialsItIsGiven(t *testing.T) {
	// With --kea-user, the password authenticates every command sent to Kea,
	// from whichever of the documented sources supplies it: the file, read
	// through the process, the inline flag, or the environment. A credential
	// lost between validation and the client is a 401 on every scrape.
	tests := []struct {
		name  string
		args  []string
		files map[string]string
		env   map[string]string
	}{
		{
			name:  "password file",
			args:  []string{"--kea-password-file=/run/secrets/kea"},
			files: map[string]string{"/run/secrets/kea": "kea-password\n"},
		},
		{
			name: "inline flag",
			args: []string{"--kea-password=kea-password"},
		},
		{
			name: "environment",
			env:  map[string]string{"KEA_PASSWORD": "kea-password"},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			fake := newFakeProcess(testCase.files, testCase.env)
			var credentials []string
			fake.proc.keaTransport = keatest.StubTransport{
				Err: keatest.ErrNoKea,
				Observe: func(req *http.Request) {
					user, password, _ := req.BasicAuth()
					credentials = append(credentials, user+":"+password)
				},
			}
			want := slices.Repeat([]string{"exporter:kea-password"}, len(round))
			exited := startRun(t, fake, "kea-prom-exporter", append([]string{"--kea-user=exporter"}, testCase.args...)...)

			// Act
			scrapeMetrics(t, fake.listener.dial(t))
			fake.deliverSignal()
			code := receive(t, exited, "run to exit")

			// Assert
			fake.assertExited(t, code, exitOK)
			if !slices.Equal(credentials, want) {
				t.Errorf("credentials sent = %q, want %q", credentials, want)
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

func TestRunAnswersHelpAndBadFlags(t *testing.T) {
	// -h is a request, not an error, so it exits 0, and its usage counts the
	// scrape budget in the round's own commands; a command line the flag
	// package cannot parse exits 2, as Go programs conventionally do, and so
	// does a stray argument, which would otherwise silently drop every flag
	// after it. Each says what was wrong, then the usage under the name the
	// program was run as.
	tests := []struct {
		name     string
		args     []string
		want     int
		wantSaid string
	}{
		{"help", []string{"-h"}, exitOK, fmt.Sprintf("budget %d of these", len(round))},
		{"unknown flag", []string{"--no-such-flag"}, exitUsage, "flag provided but not defined: -no-such-flag"},
		{"stray argument", []string{"--log-level=debug", "stray", "--kea-user=exporter"}, exitUsage, `unexpected argument "stray"`},
		{"a trailing stray argument", []string{"stray"}, exitUsage, `unexpected argument "stray"`},
		{"--version with a stray argument", []string{"--version", "stray"}, exitUsage, `unexpected argument "stray"`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			fake := newFakeProcess(nil, nil)

			// Act
			code := receive(t, startRun(t, fake, "/usr/local/bin/kea-prom-exporter", testCase.args...), "run to exit")

			// Assert
			fake.assertExited(t, code, testCase.want)
			if !strings.Contains(fake.stderr.String(), testCase.wantSaid) {
				t.Errorf("stderr = %q, want it to say %q", fake.stderr.String(), testCase.wantSaid)
			}
			if !strings.Contains(fake.stderr.String(), "Usage of /usr/local/bin/kea-prom-exporter:") {
				t.Errorf("stderr = %q, want the usage under the program's name", fake.stderr.String())
			}
			if fake.listened != nil {
				t.Error("the process listened although its command line was not one to serve")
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
	// A password that cannot be read, settings the exporter cannot run with,
	// an address it cannot bind and a server that fails each stop the process
	// with exit 1 and say why, the cause included, rather than serving
	// something broken. Nothing claims to be listening when the bind failed.
	// Signal handling is taken before the bind, so a SIGTERM once anything
	// can connect shuts down gracefully, and it is released however the
	// process then ends.
	tests := []struct {
		name        string
		args        []string
		adjust      func(*fakeProcess)
		wantLog     string
		wantCause   string
		wantAddr    string
		served      bool
		tookSignals bool
	}{
		{
			name:      "unreadable password file",
			args:      []string{"--kea-password-file=/run/secrets/absent"},
			wantLog:   "could not load the Kea password",
			wantCause: "/run/secrets/absent",
		},
		{
			name:      "a user without a password",
			args:      []string{"--kea-user=exporter"},
			wantLog:   "invalid configuration",
			wantCause: "--kea-user is set but no password",
		},
		{
			name: "an address already in use",
			args: []string{"--listen=:9999"},
			adjust: func(fake *fakeProcess) {
				fake.proc.listen = func(string, string) (net.Listener, error) {
					return nil, errors.New("bind: address already in use")
				}
			},
			wantLog:     "could not listen",
			wantCause:   "address already in use",
			wantAddr:    ":9999",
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
					strings.Contains(record.Err, testCase.wantCause) && record.Addr == testCase.wantAddr
			}
			if !slices.ContainsFunc(logged, refusal) {
				t.Errorf("logged %+v, want an error saying %q with the cause %q and address %q",
					logged, testCase.wantLog, testCase.wantCause, testCase.wantAddr)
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

func TestTheMetricsServerServesOnTheListenerAndLogsToTheGivenLogger(t *testing.T) {
	// The exporter serves on the listener it is given, and the server's own
	// errors (failed accepts, handler panics) and the shutdown messages must
	// reach the logger that carries --log-level and --log-format; anywhere
	// else they ignore both. The other collectors it is given are on
	// /metrics.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelError)
	listener := newFakeListener()
	settings := kea.Settings{Service: supportedService, Timeout: 3 * time.Second}
	collector := newCollector(kea.NewClient(settings, keatest.StubTransport{Err: keatest.ErrNoKea}), logger, clocktest.Stopped)

	// Act
	server := newMetricsServer(settings, collector, []prometheus.Collector{runtimeProbe()}, listener, logger)
	served, ok := server.httpServer.(listeningServer)
	if !ok {
		t.Fatalf("the server serves %#v, want an http.Server", server.httpServer)
	}
	metrics := serve(served.Handler, "/metrics").Body.String()
	served.ErrorLog.Print(serverErrorProbe)

	// Assert
	if served.listener != listener {
		t.Error("the server does not serve on the given listener")
	}
	if server.log != logger {
		t.Error("the server does not log to the given logger")
	}
	if !strings.Contains(metrics, runtimeProbeSample) {
		t.Errorf("/metrics = %q, want the runtime collectors' %s", metrics, runtimeProbeSample)
	}
	assertServerErrorLogged(t, records)
}

func TestTheShutdownGraceCoversEveryCommandAtItsTimeout(t *testing.T) {
	// A shutdown waits for the slowest scrape the settings allow, every
	// command of the round running to its timeout, plus a second to write it
	// out. A timeout left at zero is the default one, not no time at all.
	tests := []struct {
		name    string
		timeout time.Duration
		each    time.Duration
	}{
		{"configured", 3 * time.Second, 3 * time.Second},
		{"left at zero", 0, kea.DefaultTimeout},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			settings := kea.Settings{Service: supportedService, Timeout: testCase.timeout}
			collector := newCollector(nil, logtest.QuietLogger, clocktest.Stopped)
			want := time.Duration(len(round))*testCase.each + time.Second

			// Act
			server := newMetricsServer(settings, collector, nil, newFakeListener(), logtest.QuietLogger)

			// Assert
			if server.grace != want {
				t.Errorf("grace = %v, want %v", server.grace, want)
			}
		})
	}
}

func TestTheRegistryHoldsTheKeaCollectorAndTheExportersOwn(t *testing.T) {
	// The registry is everything /metrics shows. A collector left out of it
	// is a whole family of metrics that silently stops existing. Registering
	// a second copy of each is refused exactly when the first is there, and
	// only describes the collectors, so nothing is collected.

	// Arrange
	copies := []struct {
		name      string
		collector prometheus.Collector
	}{
		{"kea", newCollector(&collecttest.Kea{}, logtest.QuietLogger, clocktest.Stopped)},
		{"build info", buildInfoGauge(testBuild)},
		{"runtime", runtimeProbe()},
	}

	// Act
	reg := newRegistry(newCollector(&collecttest.Kea{}, logtest.QuietLogger, clocktest.Stopped),
		[]prometheus.Collector{buildInfoGauge(testBuild), runtimeProbe()})

	// Assert
	for _, second := range copies {
		assertAlreadyRegistered(t, reg, second.name, second.collector)
	}
}
