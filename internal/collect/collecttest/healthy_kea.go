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

// HealthyKea returns a Kea that answers each command of
// keatest.HealthyCaptures with its capture's arguments. A capture that
// cannot be read fails t.
func HealthyKea(t testing.TB) *Kea {
	t.Helper()
	replies := map[string]json.RawMessage{}
	for command, capture := range keatest.HealthyCaptures() {
		replies[command] = keatest.Arguments(t, capture)
	}
	return &Kea{Replies: replies}
}
