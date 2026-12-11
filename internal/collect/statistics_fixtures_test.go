package collect_test

import (
	"encoding/json"
	"log/slog"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
)

// The statistic-get-all scraper run on its own.

// statisticsCollectorOf returns a collector of the statistic-get-all scraper
// on its own, logging nowhere, its command stubbed to return arguments.
func statisticsCollectorOf(arguments json.RawMessage) *collecttest.ScraperCollector {
	return statisticsCollectorLoggingTo(logtest.QuietLogger, arguments)
}

// statisticsCollectorLoggingTo returns statisticsCollectorOf(arguments),
// logging to logger.
func statisticsCollectorLoggingTo(logger *slog.Logger, arguments json.RawMessage) *collecttest.ScraperCollector {
	return collecttest.NewScraperCollector(collect.NewStatisticsScraper(logger), arguments)
}
