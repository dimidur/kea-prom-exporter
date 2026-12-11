package collect

// The internals of collect that its external tests, in package
// collect_test, reach to build a scraper with a counter the test reads
// back, to build a command over a fake Kea, and to decode a command's
// reply: those tests use collecttest, which imports collect, so they cannot
// be in package collect themselves.

import "context"

// NewStatisticsScraper is newStatisticsScraper.
var NewStatisticsScraper = newStatisticsScraper

// NewStatusScraper is newStatusScraper.
var NewStatusScraper = newStatusScraper

// NewCommand returns the Command named name, sent through caller.
func NewCommand(caller Caller, name string) Command {
	return Command{caller: caller, name: name}
}

// Decode is decode.
func Decode[Decoded any](ctx context.Context, command Command) (Decoded, error) {
	return decode[Decoded](ctx, command)
}
