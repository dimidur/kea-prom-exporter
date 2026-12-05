package status_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
	"github.com/dimidur/kea-prom-exporter/internal/status"
)

// Tests for part.go: sending status-get and handing its reply to what reads
// it.

// slowReply is an answered command that answers only once the clock has moved
// on by delay, as a Kea that takes its time does.
type slowReply struct {
	scrapetest.AnsweredCommand
	clock *scrapetest.Clock
	delay time.Duration
}

// Send moves the clock on by delay, then answers.
func (r slowReply) Send(ctx context.Context) (json.RawMessage, error) {
	r.clock.Advance(r.delay)
	return r.AnsweredCommand.Send(ctx)
}

func TestTheClockIsReadOnceAfterTheReplyArrives(t *testing.T) {
	// Kea's times are as of its reply, so the exporter's time is read when
	// the reply arrives, not when the command was sent: a slow reply would
	// otherwise shift both timestamps by its delay. One read keeps the two
	// timestamps consistent with each other.

	// Arrange
	clock := scrapetest.ClockAt(scrapedAt)
	reads := 0
	now := func() time.Time {
		reads++
		return clock.Now()
	}
	const delay = 3 * time.Second
	part := status.NewPart(scrapetest.QuietLogger, now)
	answered := scrapetest.AnsweredCommand{Command: part.Command(), Arguments: capture(t)}
	collector := &scrapetest.PartCollector{
		Part:    part,
		Command: slowReply{AnsweredCommand: answered, clock: clock, delay: delay},
	}

	// Act
	families := scrapetest.Gather(t, collector)

	// Assert
	if reads != 1 {
		t.Errorf("the clock was read %d times in one scrape, want once", reads)
	}
	if got, want := scrapetest.SumOf(families, "kea_dhcp4_start_time_seconds"), float64(scrapedAt.Add(delay).Unix()-captureUptime); got != want {
		t.Errorf("start_time_seconds = %v, want %v, from the time the reply arrived", got, want)
	}
}

func TestThePartSendsStatusGetAndReportsItsHAList(t *testing.T) {
	// One status-get per scrape, whose HA list reaches the HA reading: the
	// primary capture reports one relationship.

	// Arrange
	collector := scraping(capture(t))

	// Act
	families := scrapetest.Gather(t, collector)

	// Assert
	if got := collector.Part.Command(); got != "status-get" {
		t.Errorf("Command = %q, want status-get", got)
	}
	if got := scrapetest.SumOf(families, "kea_dhcp4_ha_enabled"); got != 1 {
		t.Errorf("kea_dhcp4_ha_enabled = %v, want 1 for the primary capture", got)
	}
}

func TestStatusGetDecodeErrorFailsTheScrape(t *testing.T) {
	// A status-get whose arguments do not decode is a broken scrape, not an
	// absent HA hook. Swallowing the error would report kea_up 1 with no HA
	// metrics, indistinguishable from the hook not being loaded. Arguments
	// that are not an object fail the same way as an HA list that is not a
	// list, even with readable health fields beside it. The unhandled count
	// is still sent, so an alert on it keeps its series through a failed
	// scrape.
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
			collector := scraping(testCase.arguments(t))

			// Act
			families := scrapetest.Gather(t, collector)

			// Assert
			if collector.Err == nil || !strings.Contains(collector.Err.Error(), "decode status-get arguments") {
				t.Errorf("Scrape error = %v, want the decode failure attributed to status-get", collector.Err)
			}
			if got := scrapetest.FamilySize(families, "kea_exporter_unhandled_status_fields"); got != 1 {
				t.Errorf("%d unhandled_status_fields series after a failed scrape, want 1", got)
			}
		})
	}
}

func TestUnhandledStatusFieldsIsZeroOnTheCaptures(t *testing.T) {
	// The exporter reads every field it exports from the live captures, so
	// nothing in them is counted as unhandled; a count here would be a
	// reading broken against the real shape.
	for _, name := range statusCaptures {
		t.Run(name, func(t *testing.T) {
			// Arrange
			collector := scraping(keatest.Arguments(t, name))

			// Act
			families := scrapetest.Gather(t, collector)

			// Assert
			if got := scrapetest.FamilySize(families, "kea_exporter_unhandled_status_fields"); got != 1 {
				t.Errorf("%d unhandled_status_fields series, want 1", got)
			}
			if got := scrapetest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != 0 {
				t.Errorf("unhandled_status_fields = %v, want 0", got)
			}
		})
	}
}

func TestAnUnhandledFieldIsCountedAndLoggedOnce(t *testing.T) {
	// A field the exporter cannot read costs one debug line for the
	// process's lifetime and one in the count, however many scrapes see it,
	// so drift after a Kea upgrade is alertable without flooding the log.

	// Arrange
	logger, logs := scrapetest.CapturingLogger(slog.LevelDebug)
	arguments := derived(t, func(arguments map[string]any) { arguments["dhcp-state"] = "x" })
	collector := scrapingWith(logger, arguments)

	// Act
	scrapetest.CollectAll(collector)
	families := scrapetest.Gather(t, collector)

	// Assert
	if got := scrapetest.SumOf(families, "kea_exporter_unhandled_status_fields"); got != 1 {
		t.Errorf("unhandled_status_fields = %v after two scrapes, want 1", got)
	}
	logged := scrapetest.LoggedKeys(logs.String(), "unhandled status field", "field")
	if want := []string{"dhcp-state"}; !slices.Equal(logged, want) {
		t.Errorf("logged %q, want %q once", logged, want)
	}
}

func TestAMalformedHealthFieldCostsOnlyItsMetrics(t *testing.T) {
	// A health field a later Kea changes leaves out only the metrics it
	// feeds: the reply as a whole still reads, so the HA metrics and the
	// other health metrics are exported and the command does not fail.

	// Arrange
	collector := scraping(derived(t, func(arguments map[string]any) { arguments["dhcp-state"] = "x" }))

	// Act
	families := scrapetest.Gather(t, collector)

	// Assert
	if collector.Err != nil {
		t.Errorf("Scrape error = %v, want none", collector.Err)
	}
	if got := scrapetest.FamilySize(families, "kea_dhcp4_service_enabled"); got != 0 {
		t.Errorf("%d service_enabled series, want none", got)
	}
	if got := scrapetest.SumOf(families, "kea_dhcp4_ha_enabled"); got != 1 {
		t.Errorf("ha_enabled = %v, want the capture's 1", got)
	}
	if got := scrapetest.ValuesByLabel(families, "kea_dhcp4_sockets_state", "state")["ready"]; got != 1 {
		t.Errorf("sockets_state{ready} = %v, want the capture's 1", got)
	}
}
