package collect

import (
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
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
	return scraperCollectorOf(newStatisticsScraper(counter), arguments)
}
