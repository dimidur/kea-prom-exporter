package collect

// The internals of collect that its external tests, in package
// collect_test, reach to build a scraper with a counter the test reads
// back: those tests use collecttest, which imports collect, so they cannot
// be in package collect themselves.

// NewStatisticsScraper is newStatisticsScraper.
var NewStatisticsScraper = newStatisticsScraper

// NewStatusScraper is newStatusScraper.
var NewStatusScraper = newStatusScraper
