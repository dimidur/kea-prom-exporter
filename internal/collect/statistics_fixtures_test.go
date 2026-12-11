package collect_test

import (
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
)

// The statistic-get-all scraper run on its own.

// statisticsCollectorOf returns a collector of the statistic-get-all scraper
// on its own, noting what it cannot read to a counter of its own and logging
// nowhere, its command stubbed to return arguments.
func statisticsCollectorOf(arguments json.RawMessage) *collecttest.ScraperCollector {
	return statisticsCollectorNotingTo(&collecttest.KeyCounter{}, arguments)
}

// statisticsCollectorNotingTo returns statisticsCollectorOf(arguments),
// noting what it cannot read to unhandled.
func statisticsCollectorNotingTo(unhandled *collecttest.KeyCounter, arguments json.RawMessage) *collecttest.ScraperCollector {
	return collecttest.NewScraperCollector(collect.NewStatisticsScraper(unhandled), arguments)
}
