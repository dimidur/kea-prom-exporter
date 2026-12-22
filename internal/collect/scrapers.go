package collect

// The scrapers one scrape runs, built together.
//
// One reason to change: which scrapers make up a scrape, and in what order.

import "time"

// newScrapers returns the scrapers of a scrape that options turn on, in the
// order their commands are sent, those that report or pace by time reading
// it from now. Each counts what it cannot read in a counter of its own.
func newScrapers(options Options, now func() time.Time) []scraper {
	scrapers := []scraper{
		newStatisticsScraper(unhandledStatistics.newCounter()),
		newStatusScraper(unhandledStatusFields.newCounter(), now),
	}
	if options.Leases.Export != leaseExportOff {
		scrapers = append(scrapers, newLeaseScraper(options.Leases, now))
	}
	return scrapers
}
