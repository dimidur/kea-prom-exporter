package main

import (
	"testing"
	"time"
)

// Tests for scrape_timeout.go: a scrape's time limit.

func TestAScrapeLimitIsPrometheusTimeoutLessTheOffsetAtMostTheLongest(t *testing.T) {
	// The scrape must answer before Prometheus gives up, so it runs under
	// Prometheus's own timeout less the offset, but never longer than the
	// configured longest, which a long timeout would otherwise let one round
	// run past. Without a usable header it runs under the longest. Why a
	// header was not used is named by its kind, for the log.
	tests := []struct {
		name      string
		header    string
		want      time.Duration
		wantIssue headerIssue
	}{
		{"Prometheus's timeout less the offset", "10", 10*time.Second - 250*time.Millisecond, issueNone},
		{"a fractional timeout", "2.5", 2250 * time.Millisecond, issueNone},
		{"a timeout whose remainder is just under the longest", "20.2", 19950 * time.Millisecond, issueNone},
		{"a timeout whose remainder is the longest", "20.25", 20 * time.Second, issueNone},
		{"a timeout whose remainder passes the longest", "30", 20 * time.Second, issueNone},
		{"the longest timeout a duration holds", "9223372036.854775807", 20 * time.Second, issueNone},
		{"longer than a duration holds", "1e300", 20 * time.Second, issueNone},
		{"a value too large for a float", "1e400", 20 * time.Second, issueNone},
		{"infinity", "+Inf", 20 * time.Second, issueNone},
		{"an offset that would leave nothing", "0.25", 250 * time.Millisecond, issueOffsetTooLarge},
		{"an offset larger than the timeout", "0.1", 100 * time.Millisecond, issueOffsetTooLarge},
		{"no header", "", 20 * time.Second, issueNone},
		{"a header that is not seconds", "ten", 20 * time.Second, issueNotANumber},
		{"not a number", "NaN", 20 * time.Second, issueNotANumber},
		{"a zero timeout", "0", 20 * time.Second, issueNotPositive},
		{"a negative timeout", "-3", 20 * time.Second, issueNotPositive},
		{"negative infinity", "-Inf", 20 * time.Second, issueNotPositive},
		{"less than a nanosecond", "1e-12", 20 * time.Second, issueNotPositive},
		{"a value too small for a float", "1e-400", 20 * time.Second, issueNotPositive},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			timeouts := newScrapeTimeouts(20*time.Second, 250*time.Millisecond)

			// Act
			got, issue := timeouts.forHeader(testCase.header)

			// Assert
			if got != testCase.want || issue != testCase.wantIssue {
				t.Errorf("forHeader(%q) = %v, %q; want %v, %q", testCase.header, got, issue, testCase.want, testCase.wantIssue)
			}
		})
	}
}

func TestAnOffsetLongerThanTheLongestNeverLiftsTheCap(t *testing.T) {
	// An offset the header's timeout does not exceed is not taken off, and
	// the timeout used as sent is still capped by the longest: otherwise a
	// scrape could outlast both the configured limit and the shutdown grace
	// derived from it.

	// Arrange
	timeouts := newScrapeTimeouts(time.Second, 5*time.Second)

	// Act
	got, issue := timeouts.forHeader("3")

	// Assert
	if got != time.Second || issue != issueOffsetTooLarge {
		t.Errorf("forHeader(%q) = %v, %q; want 1s, %q", "3", got, issue, issueOffsetTooLarge)
	}
}

func TestUnusableSettingsFallBackRatherThanFailEveryScrape(t *testing.T) {
	// A zero or negative limit would be a deadline already past, failing
	// every scrape before it starts; a negative offset would add time past
	// Prometheus's own timeout.
	tests := []struct {
		name            string
		longest, offset time.Duration
		want            scrapeTimeouts
	}{
		{"as configured", 3 * time.Second, time.Second, scrapeTimeouts{longest: 3 * time.Second, offset: time.Second}},
		{"a zero limit", 0, time.Second, scrapeTimeouts{longest: defaultScrapeTimeout, offset: time.Second}},
		{"a negative limit", -time.Second, time.Second, scrapeTimeouts{longest: defaultScrapeTimeout, offset: time.Second}},
		{"a negative offset", 3 * time.Second, -time.Second, scrapeTimeouts{longest: 3 * time.Second, offset: 0}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange: the settings are the table's.

			// Act
			got := newScrapeTimeouts(testCase.longest, testCase.offset)

			// Assert
			if got != testCase.want {
				t.Errorf("newScrapeTimeouts(%v, %v) = %+v, want %+v", testCase.longest, testCase.offset, got, testCase.want)
			}
		})
	}
}
