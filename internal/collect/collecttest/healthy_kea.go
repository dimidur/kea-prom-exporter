package collecttest

// A Kea that answers each command of a scrape as the captured healthy
// daemon did.
//
// One reason to change: which captures a healthy Kea answers with.

import (
	"encoding/json"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// HealthyKea returns a Kea that answers statistic-get-all and status-get
// with their captured healthy replies, keatest's StatisticGetAll and
// StatusGet. A capture that cannot be read fails t.
func HealthyKea(t testing.TB) *Kea {
	t.Helper()
	return &Kea{Replies: map[string]json.RawMessage{
		"statistic-get-all": keatest.Arguments(t, keatest.StatisticGetAll),
		"status-get":        keatest.Arguments(t, keatest.StatusGet),
	}}
}
