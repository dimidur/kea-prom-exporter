package keatest

// What a Kea newer than the captured one reports: the healthy capture with
// statistics no release has added yet.
//
// One reason to change: which statistics a later Kea release is taken to add.

import (
	"encoding/json"
	"testing"
)

// FutureStatistics stand in for statistics a later Kea release adds: no Kea
// reports them, so the exporter has no mapping for them.
var FutureStatistics = []string{
	"some-future-statistic", "subnet[1].some-future-thing", "subnet[1].pool[0].some-future-thing",
}

// DriftedStatistics is the arguments of the healthy statistic-get-all capture
// with FutureStatistics added: what a Kea newer than the one supported
// reports.
func DriftedStatistics(t testing.TB) json.RawMessage {
	t.Helper()
	statistics := Statistics[json.RawMessage](t, StatisticGetAll)
	for _, key := range FutureStatistics {
		statistics[key] = json.RawMessage(`[[1,"2026-08-02 20:04:57.754194"]]`)
	}
	// Marshal cannot fail: every value is a raw message that decoded.
	arguments, _ := json.Marshal(statistics)
	return arguments
}
