package scrapetest

// What a reading of Kea's reply notes as a key it cannot read.
//
// One reason to change: what a test needs to see of the keys noted.

// Notes records each key noted, in order. It stands in for the scrape's
// UnhandledKeys wherever a reading takes something that notes a key.
type Notes []string

// Note records key.
func (n *Notes) Note(key string) { *n = append(*n, key) }
