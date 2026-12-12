package collect

// The scrapers one scrape runs, built together.
//
// One reason to change: which scrapers make up a scrape, and in what order.

import "time"

// Scrapers are the scrapers of one scrape, in the order their commands are
// sent.
type Scrapers []Scraper

// NewScrapers returns the scrapers of a scrape: statistic-get-all's, then
// status-get's, which reads the time from now. Each counts what it cannot
// read in a counter of its own.
func NewScrapers(now func() time.Time) Scrapers {
	return Scrapers{
		newStatisticsScraper(unhandledStatistics.newCounter()),
		newStatusScraper(unhandledStatusFields.newCounter(), now),
	}
}
