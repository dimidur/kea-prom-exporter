package status_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/control/controltest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/dimidur/kea-prom-exporter/internal/status"
	"github.com/dimidur/kea-prom-exporter/internal/status/statustest"
)

// Tests for scraper.go: sending status-get and handing its reply to what
// reads it.

// slowReply is a stub command that answers only once the clock has moved
// on by delay, as a Kea that takes its time does.
type slowReply struct {
	controltest.StubCommand
	clock *clocktest.Clock
	delay time.Duration
}

// Send moves the clock on by delay, then answers.
func (r slowReply) Send(ctx context.Context) (json.RawMessage, error) {
	r.clock.Advance(r.delay)
	return r.StubCommand.Send(ctx)
}

func TestTheClockIsReadOnceAfterTheReplyArrives(t *testing.T) {
	// Kea's times are as of its reply, so the exporter's time is read when
	// the reply arrives, not when the command was sent: a slow reply would
	// otherwise shift both timestamps by its delay. One read keeps the two
	// timestamps consistent with each other.

	// Arrange
	clock := clocktest.At(scrapedAt)
	reads := 0
	now := func() time.Time {
		reads++
		return clock.Now()
	}
	const delay = 3 * time.Second
	scraper := status.NewScraper(logtest.QuietLogger, now)
	stub := controltest.StubCommand{Command: scraper.Command(), Arguments: capture(t)}
	collector := &collecttest.ScraperCollector{
		Scraper: scraper,
		Command: slowReply{StubCommand: stub, clock: clock, delay: delay},
	}

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if reads != 1 {
		t.Errorf("the clock was read %d times in one scrape, want once", reads)
	}
	if got, want := promtest.SumOf(families, "kea_dhcp4_start_time_seconds"), float64(scrapedAt.Add(delay).Unix()-captureUptime); got != want {
		t.Errorf("start_time_seconds = %v, want %v, from the time the reply arrived", got, want)
	}
}

func TestTheScraperSendsStatusGetAndReportsItsHAList(t *testing.T) {
	// One status-get per scrape, whose HA list reaches the HA package: the
	// primary capture reports one relationship.

	// Arrange
	collector := collectorOf(capture(t))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := collector.Scraper.Command(); got != "status-get" {
		t.Errorf("Command = %q, want status-get", got)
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
			return derived(t, func(arguments map[string]any) { arguments["high-availability"] = "not-a-list" })
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			collector := collectorOf(testCase.arguments(t))

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if collector.Err == nil || !strings.Contains(collector.Err.Error(), "decode status-get arguments") {
				t.Errorf("Scrape error = %v, want the decode failure attributed to status-get", collector.Err)
			}
			if got := promtest.FamilySize(families, "kea_exporter_unhandled_status_fields"); got != 1 {
				t.Errorf("%d unhandled_status_fields series after a failed scrape, want 1", got)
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
	for _, family := range promtest.Gather(t, collectorOf(capture(t))) {
		if !strings.HasPrefix(family.GetName(), haPrefix) {
			others = append(others, family.GetName())
		}
	}
	if len(others) == 0 {
		t.Fatal("the healthy capture yields no family besides the HA ones")
	}
	collector := collectorOf(derived(t, func(arguments map[string]any) { arguments["high-availability"] = "not-a-list" }))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if collector.Err == nil || !strings.Contains(collector.Err.Error(), "decode status-get arguments") {
		t.Errorf("Scrape error = %v, want the decode failure attributed to status-get", collector.Err)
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

func TestUnhandledStatusFieldsIsZeroOnTheCaptures(t *testing.T) {
	// The exporter reads every field it exports from the live captures, so
	// nothing in them is counted as unhandled; a count here would be a
	// reading broken against the real shape.
	for _, name := range statusCaptures {
		t.Run(name, func(t *testing.T) {
			// Arrange
			collector := collectorOf(keatest.Arguments(t, name))

			// Act
			families := promtest.Gather(t, collector)

			// Assert
			if got := promtest.FamilySize(families, "kea_exporter_unhandled_status_fields"); got != 1 {
				t.Errorf("%d unhandled_status_fields series, want 1", got)
			}
			if got := promtest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != 0 {
				t.Errorf("unhandled_status_fields = %v, want 0", got)
			}
		})
	}
}

func TestAnHAStateTheExporterDoesNotKnowIsCountedWithTheFields(t *testing.T) {
	// The HA package notes a state it does not know to the scraper's count,
	// so one alert on the count covers the whole of status-get.

	// Arrange
	logger, logs := logtest.CapturingLogger(slog.LevelDebug)
	arguments := derived(t, func(arguments map[string]any) {
		keatest.HAServer(t, arguments, "local")["state"] = "future-state"
	})
	collector := collectorLoggingTo(logger, arguments)

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if got := promtest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != 1 {
		t.Errorf("unhandled_status_fields = %v, want 1", got)
	}
	logged := statustest.LoggedUnhandled(logs.String())
	if want := []string{"high-availability.ha-servers.local.state=future-state"}; !slices.Equal(logged, want) {
		t.Errorf("logged %q, want %q", logged, want)
	}
}

func TestAMalformedPartnerCountIsCountedWithTheFields(t *testing.T) {
	// A partner count the HA package cannot read costs only its own metric:
	// the scrape does not fail, and the field is counted and logged with the
	// fields that cannot be read.

	// Arrange
	logger, logs := logtest.CapturingLogger(slog.LevelDebug)
	arguments := derived(t, func(arguments map[string]any) {
		keatest.HAServer(t, arguments, "remote")["unacked-clients"] = "x"
	})
	collector := collectorLoggingTo(logger, arguments)

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if collector.Err != nil {
		t.Errorf("scrape error = %v for a malformed partner count, want none", collector.Err)
	}
	if got := promtest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != 1 {
		t.Errorf("unhandled_status_fields = %v, want 1", got)
	}
	logged := statustest.LoggedUnhandled(logs.String())
	if want := []string{"high-availability.ha-servers.remote.unacked-clients"}; !slices.Equal(logged, want) {
		t.Errorf("logged %q, want %q", logged, want)
	}
}

func TestAMalformedHealthFieldCostsOnlyItsMetrics(t *testing.T) {
	// A health field a later Kea changes leaves out only the metrics it
	// feeds: the reply as a whole still reads, so the HA metrics and the
	// other health metrics are exported and the command does not fail.

	// Arrange
	collector := collectorOf(derived(t, func(arguments map[string]any) { arguments["dhcp-state"] = "x" }))

	// Act
	families := promtest.Gather(t, collector)

	// Assert
	if collector.Err != nil {
		t.Errorf("Scrape error = %v, want none", collector.Err)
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
