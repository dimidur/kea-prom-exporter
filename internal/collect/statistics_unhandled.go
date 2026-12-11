package collect

// How a statistic that cannot be read is reported: counted, and logged.
//
// One reason to change: how a statistic that cannot be read is reported.

import "log/slog"

// newUnhandledStatistics returns a count of the statistics that cannot be
// read, none seen yet.
func newUnhandledStatistics() *unhandledKeys {
	return newUnhandledKeys(unhandledStatistics)
}

// unhandledStatisticNoter returns the noter that adds a statistic that
// cannot be read to unhandled, logging it to log the first time.
func unhandledStatisticNoter(unhandled unhandledCounter, log *slog.Logger) loggingNoter {
	return loggingNoter{counter: unhandled, log: log,
		message: "unhandled statistic; extend the statistics mapping to handle it", attribute: "statistic"}
}
