package collect

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for status_scraper.go: sending status-get and handing its reply to what
// reads it.

func TestTheClockIsReadOnceAfterTheReplyArrives(t *testing.T) {
	// Kea's times are as of its reply, so the exporter's time is read when
	// the reply arrives, not when the command was sent: a slow reply would
	// otherwise shift both timestamps by its delay. One read keeps the two
	// timestamps consistent with each other.

	// Arrange
	clock := clocktest.At(statusScrapedAt)
	reads := 0
	now := func() time.Time {
		reads++
		return clock.Now()
	}
	const delay = 3 * time.Second
	scraper := newStatusScraper(&collecttest.KeyRecorder{}, now)
	// A Kea that takes its time: the clock moves on by delay before it
	// answers.
	slowKea := &collecttest.Kea{
		Replies: map[string]json.RawMessage{cmdStatusGet: statusCapture(t)},
		OnCall:  func(string) { clock.Advance(delay) },
	}
	collector := newScraperCollector(scraper, slowKea)

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if reads != 1 {
		t.Errorf("the clock was read %d times in one scrape, want once", reads)
	}
	if got, want := promtest.SumOf(families, "kea_dhcp4_start_time_seconds"), float64(statusScrapedAt.Add(delay).Unix()-statusCaptureUptime); got != want {
		t.Errorf("start_time_seconds = %v, want %v, from the time the reply arrived", got, want)
	}
}

func TestTheScraperSendsStatusGetAndReportsItsHAList(t *testing.T) {
	// One status-get per scrape, whose HA list is read too: the primary
	// capture reports one relationship.

	// Arrange
	scraper := newStatusScraper(&collecttest.KeyRecorder{}, clocktest.At(statusScrapedAt).Now)
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{"status-get": statusCapture(t)}}
	collector := newScraperCollector(scraper, kea)

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if sent := kea.Commands(); !slices.Equal(sent, []string{"status-get"}) {
		t.Errorf("a scrape sent %q, want status-get once", sent)
	}
	if got := promtest.SumOf(families, "kea_dhcp4_ha_enabled"); got != 1 {
		t.Errorf("kea_dhcp4_ha_enabled = %v, want 1 for the primary capture", got)
	}
}

func TestStatusGetDecodeErrorFailsTheScrape(t *testing.T) {
	// A status-get whose arguments do not decode is a broken scrape.
	// Swallowing the error would report kea_up 1 for a reply whose HA state
	// could not be read. Arguments that are not an object, and an HA list
	// that is not a list, both fail the command, and the error names
	// status-get. The unhandled count is still sent, so an alert on it keeps
	// its series through a failed scrape.
	tests := []struct {
		name      string
		arguments func(t *testing.T) json.RawMessage
	}{
		{"arguments that are not an object", func(*testing.T) json.RawMessage { return json.RawMessage(`[]`) }},
		{"an HA list that is not a list", func(t *testing.T) json.RawMessage {
			return derivedStatus(t, func(arguments map[string]any) { arguments["high-availability"] = "not-a-list" })
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			unhandled := &collecttest.KeyRecorder{}
			collector := statusCollectorCountingIn(unhandled, testCase.arguments(t))

			// Act
			promtest.CollectAll(collector)

			// Assert
			if outcome := collector.outcome(cmdStatusGet); !isDecodeFailureOf(outcome, cmdStatusGet) {
				t.Errorf("status-get went %+v, want failed by a decode error that names it", outcome)
			}
			if unhandled.Emits != 1 {
				t.Errorf("the unhandled count was sent %d times by a failed scrape, want once", unhandled.Emits)
			}
		})
	}
}

func TestAnHAListThatDoesNotDecodeKeepsTheDaemonHealth(t *testing.T) {
	// An HA list that does not decode fails the command, and no HA metric
	// is sent, but the daemon's health fields beside it are exported as on
	// any scrape.

	// Arrange: every family the healthy capture yields apart from the HA ones.
	const haPrefix = "kea_dhcp4_ha_"
	var others []string
	for _, family := range promtest.Gather(t, statusCollectorOf(statusCapture(t))) {
		if !strings.HasPrefix(family.GetName(), haPrefix) {
			others = append(others, family.GetName())
		}
	}
	if len(others) == 0 {
		t.Fatal("the healthy capture yields no family besides the HA ones")
	}
	collector := statusCollectorOf(derivedStatus(t, func(arguments map[string]any) { arguments["high-availability"] = "not-a-list" }))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if outcome := collector.outcome(cmdStatusGet); !isDecodeFailureOf(outcome, cmdStatusGet) {
		t.Errorf("status-get went %+v, want failed by a decode error that names it", outcome)
	}
	for _, family := range others {
		if got := promtest.FamilySize(families, family); got == 0 {
			t.Errorf("%s has no series beside an HA list that does not decode, want it exported", family)
		}
	}
	for _, family := range families {
		if strings.HasPrefix(family.GetName(), haPrefix) {
			t.Errorf("%s exported from an HA list that does not decode, want no HA metric", family.GetName())
		}
	}
}

func TestNothingIsUnhandledOnTheCaptures(t *testing.T) {
	// The exporter reads every field it exports from the live captures, so
	// nothing in them is noted as unhandled; a note here would be a reading
	// broken against the real shape. The count is still sent, once.
	for _, name := range statusCaptures {
		t.Run(name, func(t *testing.T) {
			// Arrange
			unhandled := &collecttest.KeyRecorder{}
			collector := statusCollectorCountingIn(unhandled, keatest.Arguments(t, name))

			// Act
			promtest.CollectAll(collector)

			// Assert
			if len(unhandled.Keys) != 0 || unhandled.Emits != 1 {
				t.Errorf("noted %q and sent the count %d times, want nothing noted and the count sent once",
					unhandled.Keys, unhandled.Emits)
			}
		})
	}
}

func TestAnHAStateTheExporterDoesNotKnowIsNotedWithTheFields(t *testing.T) {
	// An HA state the exporter does not know is noted to the scraper's count,
	// so one alert on the count covers the whole of status-get.

	// Arrange
	unhandled := &collecttest.KeyRecorder{}
	arguments := derivedStatus(t, func(arguments map[string]any) {
		keatest.HAServer(t, arguments, "local")["state"] = "future-state"
	})
	collector := statusCollectorCountingIn(unhandled, arguments)

	// Act
	promtest.CollectAll(collector)

	// Assert
	if want := []string{"high-availability.ha-servers.local.state=future-state"}; !slices.Equal(unhandled.Keys, want) {
		t.Errorf("noted %q, want %q", unhandled.Keys, want)
	}
}

func TestAMalformedPartnerCountIsNotedWithTheFields(t *testing.T) {
	// A partner count that cannot be read costs only its own metric:
	// the scrape does not fail, and the field is noted with the fields that
	// cannot be read.

	// Arrange
	unhandled := &collecttest.KeyRecorder{}
	arguments := derivedStatus(t, func(arguments map[string]any) {
		keatest.HAServer(t, arguments, "remote")["unacked-clients"] = "x"
	})
	collector := statusCollectorCountingIn(unhandled, arguments)

	// Act
	promtest.CollectAll(collector)

	// Assert
	if outcome := collector.outcome(cmdStatusGet); outcome.kind != succeeded {
		t.Errorf("status-get went %+v for a malformed partner count, want succeeded", outcome)
	}
	if want := []string{"high-availability.ha-servers.remote.unacked-clients"}; !slices.Equal(unhandled.Keys, want) {
		t.Errorf("noted %q, want %q", unhandled.Keys, want)
	}
}

func TestAMalformedHealthFieldCostsOnlyItsMetrics(t *testing.T) {
	// A health field a later Kea changes leaves out only the metrics it
	// feeds: the reply as a whole still reads, so the HA metrics and the
	// other health metrics are exported and the command does not fail.

	// Arrange
	collector := statusCollectorOf(derivedStatus(t, func(arguments map[string]any) { arguments["dhcp-state"] = "x" }))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if outcome := collector.outcome(cmdStatusGet); outcome.kind != succeeded {
		t.Errorf("status-get went %+v, want succeeded", outcome)
	}
	if got := promtest.FamilySize(families, "kea_dhcp4_service_enabled"); got != 0 {
		t.Errorf("%d service_enabled series, want none", got)
	}
	if got := promtest.SumOf(families, "kea_dhcp4_ha_enabled"); got != 1 {
		t.Errorf("ha_enabled = %v, want the capture's 1", got)
	}
	if got := promtest.ValuesByLabel(families, "kea_dhcp4_sockets_state", "state")["ready"]; got != 1 {
		t.Errorf("sockets_state{ready} = %v, want the capture's 1", got)
	}
}

func TestAScrapeLeavesTheHAListItReadInTheRoundsReadings(t *testing.T) {
	// The lease scraper later in the round picks the active export's leases
	// by the HA list this status-get read, so the scrape leaves it in the
	// round's readings: its relationships when it read one, and nothing read
	// when status-get failed or its HA list could not be read, so that the
	// round exports no lease as this server's rather than every lease, or
	// none, on a list it never had. A reply without HA is a list read with
	// no relationship, which selects every lease.
	tests := []struct {
		name      string
		arguments func(t *testing.T) json.RawMessage
		err       error
		wantModes []string
		wantRead  bool
	}{
		{"a hot-standby primary", statusCapture, nil, []string{"hot-standby"}, true},
		{"no HA", func(t *testing.T) json.RawMessage { return keatest.Arguments(t, keatest.StatusGetNoHA) }, nil, []string{}, true},
		{"status-get failing", statusCapture, errKeaRestarting, []string{}, false},
		{"an HA list that is not a list", func(t *testing.T) json.RawMessage {
			return derivedStatus(t, func(arguments map[string]any) { arguments[haListField] = "not-a-list" })
		}, nil, []string{}, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := &collecttest.Kea{
				Replies: map[string]json.RawMessage{cmdStatusGet: testCase.arguments(t)},
				Errs:    map[string]error{cmdStatusGet: testCase.err},
			}
			scraper := newStatusScraper(&collecttest.KeyRecorder{}, clocktest.Stopped)
			recorder := newOutcomeRecorder(kea, scraper.Commands())
			out := make(chan prometheus.Metric, 1000)
			readings := &roundReadings{}

			// Act
			scraper.Scrape(t.Context(), recorder, readings, out, logtest.QuietLogger)

			// Assert
			modes := []string{}
			for _, read := range readings.haList {
				modes = append(modes, read.HAMode)
			}
			if !slices.Equal(modes, testCase.wantModes) || readings.haListRead != testCase.wantRead {
				t.Errorf("the readings hold relationships of modes %q, read %v; want %q, %v",
					modes, readings.haListRead, testCase.wantModes, testCase.wantRead)
			}
		})
	}
}
