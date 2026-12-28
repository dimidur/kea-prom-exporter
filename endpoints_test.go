package main

import (
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// Tests for endpoints.go, through the whole process: which metrics /metrics
// and /probe serve, and that the Keas behind /probe have nothing in common.
// What /metrics serves of a single Kea is run_test.go's and contract_test.go's.

// targetsPath is where the fake process finds its targets file.
const targetsPath = "/etc/kea-prom-exporter/targets.yaml"

// twoTargets are the files of a process with two targets: kea1, whose
// credentials are exporter and kea1-password, and kea2, which has none.
func twoTargets() map[string]string {
	return map[string]string{
		targetsPath: `targets:
  kea1:
    url: http://kea1.test:8001/
    user: exporter
    password_file: /run/secrets/kea1
  kea2:
    url: http://kea2.test:8001/
`,
		"/run/secrets/kea1": "kea1-password\n",
	}
}

// keasByHost is a transport that hands each request to the Kea of its URL's
// host. A request to any other host fails with keatest.ErrNoKea.
type keasByHost map[string]http.RoundTripper

// RoundTrip answers req as the Kea of its host does.
func (k keasByHost) RoundTrip(req *http.Request) (*http.Response, error) {
	if kea, ok := k[req.URL.Host]; ok {
		return kea.RoundTrip(req)
	}
	return nil, keatest.ErrNoKea
}

// startTwoTargets runs a process with twoTargets in the background, kea1 and
// kea2 answering for them, with args beside --targets-file.
func startTwoTargets(t *testing.T, kea1, kea2 http.RoundTripper, args ...string) (*fakeProcess, <-chan int) {
	t.Helper()
	fake := newFakeProcess(twoTargets(), nil)
	fake.proc.keaTransport = keasByHost{"kea1.test:8001": kea1, "kea2.test:8001": kea2}
	return fake, startRun(t, fake, "kea-prom-exporter", append([]string{"--targets-file=" + targetsPath, "--log-format=json"}, args...)...)
}

// scraped returns the families that a scrape of path shows, by name, failing
// the test unless it is answered 200.
func scraped(t *testing.T, fake *fakeProcess, path string) map[string]*dto.MetricFamily {
	t.Helper()
	status, body, err := fetchPath(fake.listener.dial(t), path, http.Header{})
	if err != nil || status != http.StatusOK {
		t.Fatalf("%s = %d %q, %v; want 200", path, status, body, err)
	}
	return exposed(t, body)
}

func TestATargetExportsTheContractAndMetricsOnlyTheExportersOwn(t *testing.T) {
	// The exporter's own metrics shown for each target would count one
	// process once per Kea in every sum, and a Kea's metrics at /metrics
	// would have no instance to tell them by. So each path shows its own and
	// nothing of the other's, and a target the same families, types and
	// labels as a single Kea. The log lists the targets served, so one
	// missing from the file shows at the start.

	// Arrange
	fake, exited := startTwoTargets(t, exportsControlSocket(t), exportsControlSocket(t), leaseExportOn, subnetExportOn, poolStatisticsOn)

	// Act
	probe := scraped(t, fake, "/probe?target=kea1")
	metrics := scraped(t, fake, "/metrics")
	fake.deliverSignal()
	receive(t, exited, "run to exit")

	// Assert
	assertExportsExactly(t, slices.Collect(maps.Values(probe)), withoutFamilies(metricContract, []string{"kea_exporter_build_info"}))
	if got, want := slices.Sorted(maps.Keys(metrics)), []string{"kea_exporter_build_info", promhttpErrors, "runtime_probe"}; !slices.Equal(got, want) {
		t.Errorf("/metrics shows %q, want %q", got, want)
	}
	if served := targetsLogged(t, fake.stderr.String(), "target served"); !slices.Equal(served, []string{"kea1", "kea2"}) {
		t.Errorf("targets logged as served = %q, want kea1 and kea2", served)
	}
}

// targetsLogged returns the target of each JSON log record of stderr whose
// message is message, in the order logged.
func targetsLogged(t *testing.T, stderr, message string) []string {
	t.Helper()
	var targets []string
	for line := range strings.Lines(stderr) {
		var record struct{ Msg, Target string }
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line %q is not JSON: %v", line, err)
		}
		if record.Msg == message {
			targets = append(targets, record.Target)
		}
	}
	return targets
}

func TestAProbeRunsUnderPrometheusTimeoutLessTheOffset(t *testing.T) {
	// A probe of a Kea that hangs must be answered, with kea_up 0, before
	// Prometheus gives up on it, or the dead Kea shows as a dead exporter.

	// Arrange
	remaining := make(chan time.Duration, commandsPerScrape(t))
	kea1 := keatest.StubTransport{Err: keatest.ErrNoKea, Observe: func(req *http.Request) {
		deadline, _ := req.Context().Deadline()
		remaining <- time.Until(deadline)
	}}
	fake, exited := startTwoTargets(t, kea1, exportsControlSocket(t), "--kea-timeout=1m", "--scrape-timeout-offset=5s")
	header := http.Header{}
	header.Set(scrapeTimeoutHeader, "30")

	// Act
	status, _, err := fetchPath(fake.listener.dial(t), "/probe?target=kea1", header)
	fake.deliverSignal()
	receive(t, exited, "run to exit")
	first := receive(t, remaining, "a command to reach kea1")

	// Assert
	if err != nil || status != http.StatusOK {
		t.Errorf("the probe is answered %d, %v; want 200", status, err)
	}
	limit := 25 * time.Second
	if first > limit || first < limit-testWait {
		t.Errorf("a command reached kea1 with %v left, want just under %v", first, limit)
	}
}

func TestATargetsFailedScrapeIsCountedAndLoggedWithItsName(t *testing.T) {
	// A scrape that fails to gather is answered 500, which says nothing of
	// why; the count is at /metrics with the exporter's own, and the log has
	// to say which target it was.

	// Arrange
	logger, records := logtest.CapturingLogger(slog.LevelInfo)
	own := newRegistry()
	paths := endpoints{timeouts: newScrapeTimeouts(time.Minute, 0), own: own, log: logger}
	failing := immediateGatherer{newRegistry(failingCollector{prometheus.NewDesc("failing", "Always fails.", nil, nil)})}
	handler := paths.serving(failing, logger.With("target", "kea1"))

	// Act
	response := serve(handler, "/probe?target=kea1")
	counted, err := own.Gather()

	// Assert
	if response.Code != http.StatusInternalServerError {
		t.Errorf("the scrape is answered %d, want 500", response.Code)
	}
	if causes := promtest.ValuesByLabel(counted, promhttpErrors, "cause"); err != nil || causes["gathering"] != 1 {
		t.Errorf("failed scrapes counted = %v, %v; want gathering 1", causes, err)
	}
	named := func(record logtest.Record) bool {
		return record.Level == slog.LevelError && record.Attrs["target"].String() == "kea1"
	}
	if !slices.ContainsFunc(records.All(), named) {
		t.Errorf("logged %+v, want the failure with its target", records.All())
	}
}

func TestEachTargetsKeaIsSentOnlyItsOwnCredentials(t *testing.T) {
	// A password sent to another target's Kea is a credential given away.

	// Arrange
	sent := map[string][]string{}
	observe := func(req *http.Request) {
		user, password, _ := req.BasicAuth()
		sent[req.URL.Host] = append(sent[req.URL.Host], user+":"+password)
	}
	kea := keatest.StubTransport{Err: keatest.ErrNoKea, Observe: observe}
	fake, exited := startTwoTargets(t, kea, kea)
	perScrape := commandsPerScrape(t)
	want := map[string][]string{
		"kea1.test:8001": slices.Repeat([]string{"exporter:kea1-password"}, perScrape),
		"kea2.test:8001": slices.Repeat([]string{":"}, perScrape),
	}

	// Act
	scraped(t, fake, "/probe?target=kea1")
	scraped(t, fake, "/probe?target=kea2")
	fake.deliverSignal()
	receive(t, exited, "run to exit")

	// Assert
	if !maps.EqualFunc(sent, want, slices.Equal) {
		t.Errorf("credentials sent = %q, want %q", sent, want)
	}
}

func TestTargetsShowNothingOfEachOther(t *testing.T) {
	// The exporter keeps failures and leases between scrapes. Kept in common,
	// one Kea's failures would alert on another, and one peer's leases would
	// be counted twice. kea2 answers no command here but the lease table's,
	// and holds no lease.

	// Arrange
	kea2 := keatest.ControlSocket{Replies: map[string][]byte{"lease4-get-page": keatest.Reply(t, keatest.Lease4GetPageEmpty321)}}
	fake, exited := startTwoTargets(t, exportsControlSocket(t), kea2, leaseExportOn)

	// Act
	scraped(t, fake, "/probe?target=kea1")
	second := slices.Collect(maps.Values(scraped(t, fake, "/probe?target=kea2")))
	first := slices.Collect(maps.Values(scraped(t, fake, "/probe?target=kea1")))
	fake.deliverSignal()
	receive(t, exited, "run to exit")

	// Assert
	const leases = "kea_dhcp4_lease_expiry_time_seconds"
	if up, failures := promtest.SumOf(first, "kea_up"), promtest.SumOf(first, "kea_scrape_errors_total"); up != 1 || failures != 0 {
		t.Errorf("kea1 shows kea_up %v and %v failures, want 1 and none", up, failures)
	}
	if up, failures := promtest.SumOf(second, "kea_up"), promtest.SumOf(second, "kea_scrape_errors_total"); up != 0 || failures != 2 {
		t.Errorf("kea2 shows kea_up %v and %v failures, want 0 and its two failed commands", up, failures)
	}
	if held, shown := promtest.FamilySize(first, leases), promtest.FamilySize(second, leases); held == 0 || shown != 0 {
		t.Errorf("kea1 shows %d leases and kea2 %d, want some and none", held, shown)
	}
	if failed := targetsLogged(t, fake.stderr.String(), "control command failed"); !slices.Equal(failed, []string{"kea2", "kea2"}) {
		t.Errorf("failed commands logged for targets %q, want kea2's two", failed)
	}
}

func TestATargetIsScrapedWhileTheKeaOfAnotherHangs(t *testing.T) {
	// One dead Kea must not hold up the others, or a failover would blind
	// the exporter to the peer that took over.

	// Arrange
	arrived := make(chan struct{}, commandsPerScrape(t))
	release := make(chan struct{})
	hanging := keatest.StubTransport{Err: keatest.ErrNoKea, Observe: func(req *http.Request) {
		arrived <- struct{}{}
		select {
		case <-release:
		case <-req.Context().Done():
		}
	}}
	fake, exited := startTwoTargets(t, hanging, exportsControlSocket(t), "--kea-timeout=1m")
	conn := fake.listener.dial(t)
	hung := make(chan error, 1)
	go func() {
		_, _, err := fetchPath(conn, "/probe?target=kea1", http.Header{})
		hung <- err
	}()
	receive(t, arrived, "kea1's first command")

	// Act
	second := scraped(t, fake, "/probe?target=kea2")
	stillHung := len(hung) == 0
	close(release)
	receive(t, hung, "kea1's scrape")
	fake.deliverSignal()
	receive(t, exited, "run to exit")

	// Assert
	if up := promtest.SumOf(slices.Collect(maps.Values(second)), "kea_up"); up != 1 || !stillHung {
		t.Errorf("kea2 shows kea_up %v with kea1 still hanging %v, want 1 and true", up, stillHung)
	}
}

func TestAProbeOfNoConfiguredTargetReachesNoKea(t *testing.T) {
	// Whoever reaches the port can ask for any target, so a request for one
	// that is not configured, an address above all, must send nothing, with a
	// targets file or without one.
	probes := []string{"/probe?target=http://admin:" + sentinelPassword + "@elsewhere.test/", "/probe?target=elsewhere.test:8001", "/probe?target=" + sentinelPassword}
	tests := []struct {
		name string
		args []string
	}{
		{"with a targets file", []string{"--targets-file=" + targetsPath}},
		{"with a single Kea", []string{"--kea-url=http://kea.test:8001/"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			fake := newFakeProcess(twoTargets(), nil)
			var sent []string
			fake.proc.keaTransport = keatest.StubTransport{Err: keatest.ErrNoKea, Observe: func(req *http.Request) { sent = append(sent, req.URL.Host) }}
			exited := startRun(t, fake, "kea-prom-exporter", append(testCase.args, "--log-level=debug")...)

			// Act
			var statuses []int
			var answers strings.Builder
			for _, probe := range probes {
				status, body, err := fetchPath(fake.listener.dial(t), probe, http.Header{})
				if err != nil {
					t.Fatalf("fetch: %v", err)
				}
				statuses = append(statuses, status)
				answers.WriteString(body)
			}
			fake.deliverSignal()
			receive(t, exited, "run to exit")

			// Assert
			if want := slices.Repeat([]int{http.StatusNotFound}, len(probes)); !slices.Equal(statuses, want) {
				t.Errorf("the probes are answered %v, want %v", statuses, want)
			}
			if len(sent) != 0 {
				t.Errorf("commands were sent to %q, want none", sent)
			}
			if holdsSecret(answers.String()) || holdsSecret(fake.stderr.String()) {
				t.Errorf("answered %q and logged %q, want nothing of the request in either", answers.String(), fake.stderr.String())
			}
		})
	}
}
