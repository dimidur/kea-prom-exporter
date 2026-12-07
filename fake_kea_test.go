package main

import (
	"encoding/json"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// A Kea that answers every command of a round with its captured healthy
// reply. The fake Kea is internal/collect/collecttest's, and the captured
// replies are internal/kea/keatest's.

// healthyKea answers each command of a scrape with its captured healthy
// reply.
func healthyKea(t *testing.T) *collecttest.Kea {
	t.Helper()
	return &collecttest.Kea{Replies: map[string]json.RawMessage{
		"statistic-get-all": keatest.Arguments(t, keatest.StatisticGetAll),
		"status-get":        keatest.Arguments(t, keatest.StatusGet),
	}}
}
