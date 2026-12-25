package collect

// The scrapers one scrape runs, built together.
//
// One reason to change: which scrapers make up a scrape, and in what order.

import (
	"fmt"
	"log/slog"
	"time"
)

// newScrapers returns the scrapers of a scrape that options turn on, in the
// order their commands are sent: the order of importance, the long reads
// last (CONTRIBUTING.md, "A scrape reads in order of importance"). Those that
// report or pace by time read it from now; those that log while being built
// log to log. Each counts what it cannot read in a counter of its own. It
// panics with errNoSuchLeaseExport on a lease export no export has, so the
// exporter stops at start.
func newScrapers(options Options, now func() time.Time, log *slog.Logger) []scraper {
	scrapers := []scraper{
		newStatisticsScraper(unhandledStatistics.newCounter(), options.Statistics),
		newStatusScraper(unhandledStatusFields.newCounter(), now),
	}
	if options.Subnets.Export {
		scrapers = append(scrapers, newSubnetScraper(options.Subnets, now, log))
	}
	switch options.Leases.Export {
	case leaseExportOff:
		// No lease command is sent.
	case leaseExportAll, leaseExportActive:
		scrapers = append(scrapers, newLeaseScraper(options.Leases, now))
	default:
		panic(fmt.Errorf("collect: %w: %d", errNoSuchLeaseExport, int(options.Leases.Export)))
	}
	return scrapers
}
