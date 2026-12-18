package main

// How long one scrape may take: Prometheus's scrape timeout less an offset,
// capped by a configured limit, which also stands when Prometheus sends none.
//
// One reason to change: how a scrape's time limit is chosen.

import (
	"errors"
	"math"
	"strconv"
	"time"
)

// scrapeTimeoutHeader is the header Prometheus sends its scrape timeout in,
// in seconds.
const scrapeTimeoutHeader = "X-Prometheus-Scrape-Timeout-Seconds"

// defaultScrapeTimeout is the longest a scrape may take when no positive
// limit is configured. It equals Prometheus's default scrape timeout, so it
// never shortens a scrape that runs under that default.
const defaultScrapeTimeout = 10 * time.Second

// defaultScrapeOffset is the offset taken off Prometheus's scrape timeout
// unless one is configured, as mysqld_exporter's --timeout-offset default.
const defaultScrapeOffset = 250 * time.Millisecond

// headerIssue is why a scrape timeout header was not used as Prometheus sent
// it. It names a kind of problem, never the header's value.
type headerIssue string

// The kinds of headerIssue.
const (
	issueNone           headerIssue = ""
	issueNotANumber     headerIssue = "not a number of seconds"
	issueNotPositive    headerIssue = "not a positive time"
	issueOffsetTooLarge headerIssue = "no longer than the offset"
)

// scrapeTimeouts chooses a scrape's time limit. longest is the most any
// scrape may take, and the limit when Prometheus sends no usable scrape
// timeout; offset is taken off the one it sends, leaving time to answer
// before Prometheus gives up.
type scrapeTimeouts struct {
	longest time.Duration
	offset  time.Duration
}

// newScrapeTimeouts returns the scrapeTimeouts for the configured longest
// and offset: a longest that is zero or negative becomes
// defaultScrapeTimeout, and a negative offset is none.
func newScrapeTimeouts(longest, offset time.Duration) scrapeTimeouts {
	if longest <= 0 {
		longest = defaultScrapeTimeout
	}
	return scrapeTimeouts{longest: longest, offset: max(offset, 0)}
}

// forHeader is the limit for a scrape whose request carried header as its
// scrape timeout, and why header was not used as sent, if it was not: that
// timeout less the offset, or the timeout itself when the offset would leave
// nothing, at most longest either way; and longest when header is empty, or
// is not a positive number of seconds.
func (s scrapeTimeouts) forHeader(header string) (time.Duration, headerIssue) {
	if header == "" {
		return s.longest, issueNone
	}
	// Out of range, ParseFloat returns the infinity or zero nearest the
	// value, which the checks below place.
	seconds, err := strconv.ParseFloat(header, 64)
	switch {
	case err != nil && !errors.Is(err, strconv.ErrRange), math.IsNaN(seconds):
		return s.longest, issueNotANumber
	case seconds <= 0:
		return s.longest, issueNotPositive
	case seconds >= s.longest.Seconds()+s.offset.Seconds():
		return s.longest, issueNone
	}
	timeout := time.Duration(seconds * float64(time.Second))
	if timeout <= 0 {
		return s.longest, issueNotPositive
	}
	if s.offset >= timeout {
		return min(timeout, s.longest), issueOffsetTooLarge
	}
	return timeout - s.offset, issueNone
}
