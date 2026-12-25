package collect

import (
	"encoding/json"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// The statistic-get-all scraper run on its own.

// statisticsCollectorOf returns a collector of the statistic-get-all scraper
// on its own, counting what it cannot read in a recorder of its own and
// logging nowhere, against a Kea that answers its command with arguments, or
// with no reply while arguments is nil.
func statisticsCollectorOf(arguments json.RawMessage) *scraperCollector {
	return statisticsCollectorCountingIn(&collecttest.KeyRecorder{}, arguments)
}

// statisticsCollectorCountingIn returns statisticsCollectorOf(arguments),
// counting what it cannot read in counter.
func statisticsCollectorCountingIn(counter *collecttest.KeyRecorder, arguments json.RawMessage) *scraperCollector {
	return statisticsCollectorWith(StatisticsOptions{}, counter, arguments)
}

// derivedStatistics returns the arguments of the real statistic-get-all
// capture, a healthy server with subnet 1 configured, as edit leaves them.
func derivedStatistics(t *testing.T, edit func(stats map[string]any)) json.RawMessage {
	t.Helper()
	return keatest.DerivedArguments(t, keatest.StatisticGetAll, edit)
}

// keaSamples is a statistic's samples as Kea writes them: one, holding
// value.
func keaSamples(value any) []any {
	return []any{[]any{value, "2026-12-25 10:00:00.000000"}}
}

// statisticsCollectorWith returns statisticsCollectorCountingIn(counter,
// arguments), its scraper exporting statistics as options say.
func statisticsCollectorWith(options StatisticsOptions, counter *collecttest.KeyRecorder, arguments json.RawMessage) *scraperCollector {
	return scraperCollectorOf(newStatisticsScraper(counter, options), arguments)
}
