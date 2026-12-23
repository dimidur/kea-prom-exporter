package collect

// The scrapers one scrape runs, built together.
//
// One reason to change: which scrapers make up a scrape, and in what order.

import (
	"fmt"
	"time"
)

// newScrapers returns the scrapers of a scrape that options turn on, in the
// order their commands are sent, those that report or pace by time reading
// it from now. Each counts what it cannot read in a counter of its own. The
// active lease export scrapes status-get and the leases in one scraper, so
// that the HA list a scrape reads picks that scrape's leases. It panics
// with errNoSuchLeaseExport on a lease export no export has, so the
// exporter stops at start.
func newScrapers(options Options, now func() time.Time) []scraper {
	scrapers := []scraper{newStatisticsScraper(unhandledStatistics.newCounter())}
	status := newStatusScraper(unhandledStatusFields.newCounter(), now)
	switch options.Leases.Export {
	case leaseExportOff:
		scrapers = append(scrapers, status)
	case leaseExportAll:
		scrapers = append(scrapers, status, newLeaseScraper(options.Leases, now))
	case leaseExportActive:
		scrapers = append(scrapers, newServedLeaseScraper(status, newLeaseScraper(options.Leases, now)))
	default:
		panic(fmt.Errorf("collect: %w: %d", errNoSuchLeaseExport, int(options.Leases.Export)))
	}
	return scrapers
}
