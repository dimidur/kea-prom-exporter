package main

import (
	"encoding/json"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/scrape/scrapetest"
)

// The Kea the tests of a whole round scrape. What tests of a scrape need is
// in internal/scrape/scrapetest, and Kea's captured replies are in
// internal/kea/keatest.

// healthyKea answers each command of a scrape with its captured healthy
// reply.
func healthyKea(t *testing.T) *scrapetest.Kea {
	t.Helper()
	return &scrapetest.Kea{Replies: map[string]json.RawMessage{
		"statistic-get-all": keatest.Arguments(t, keatest.StatisticGetAll),
		"status-get":        keatest.Arguments(t, keatest.StatusGet),
	}}
}
