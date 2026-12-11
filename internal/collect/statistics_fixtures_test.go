package collect_test

import (
	"encoding/json"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
)

// The statistic-get-all scraper run on its own.

// statisticsCollectorOf returns a collector of the statistic-get-all scraper
// on its own, noting what it cannot read to a counter of its own and logging
// nowhere, against a Kea that answers its command with arguments, or with no
// reply while arguments is nil.
func statisticsCollectorOf(arguments json.RawMessage) *collect.ScraperCollector {
	return statisticsCollectorNotingTo(&collect.KeyCounter{}, arguments)
}

// statisticsCollectorNotingTo returns statisticsCollectorOf(arguments),
// noting what it cannot read to unhandled.
func statisticsCollectorNotingTo(unhandled *collect.KeyCounter, arguments json.RawMessage) *collect.ScraperCollector {
	scraper := collect.NewStatisticsScraper(unhandled)
	kea := &collecttest.Kea{Replies: map[string]json.RawMessage{scraper.Command(): arguments}}
	return collect.NewScraperCollector(scraper, kea)
}
