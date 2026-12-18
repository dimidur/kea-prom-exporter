package collect

// The scrapers one scrape runs, built together.
//
// One reason to change: which scrapers make up a scrape, and in what order.

import "time"

// newScrapers returns the scrapers of a scrape, in the order their commands
// are sent, those that report times reading them from now. Each counts what
// it cannot read in a counter of its own.
func newScrapers(now func() time.Time) []scraper {
	return []scraper{
		newStatisticsScraper(unhandledStatistics.newCounter()),
		newStatusScraper(unhandledStatusFields.newCounter(), now),
	}
}
