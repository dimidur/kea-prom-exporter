package collect

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// The status-get scraper run on its own, and the payloads it is run with.

// statusScrapedAt is when every status-get test's scrape happens, by its own
// clock: late in a second, as a real scrape can be, so a time that kept the
// fraction or rounded it to the nearest second would show.
var statusScrapedAt = time.Unix(1_800_000_000, 900_000_000)

// The uptime and reload, in seconds, of the primary's status-get capture
// (keatest.StatusGet).
const (
	statusCaptureUptime = 858102
	statusCaptureReload = 690861
)

// statusCollectorOf returns a collector of the status-get scraper on its
// own, counting what it cannot read in a recorder of its own and logging
// nowhere, scraping at statusScrapedAt, against a Kea that answers its
// command with arguments.
func statusCollectorOf(arguments json.RawMessage) *scraperCollector {
	return statusCollectorCountingIn(&collecttest.KeyRecorder{}, arguments)
}

// statusCollectorCountingIn returns statusCollectorOf(arguments), counting
// what it cannot read in counter.
func statusCollectorCountingIn(counter *collecttest.KeyRecorder, arguments json.RawMessage) *scraperCollector {
	return scraperCollectorOf(newStatusScraper(counter, clocktest.At(statusScrapedAt).Now), arguments)
}

// statusCaptures are the status-get captures, all of a healthy daemon: the
// two peers of a live HA pair, and the Kea the compatibility check runs.
var statusCaptures = []string{keatest.StatusGet, keatest.StatusGetStandby, keatest.StatusGetNoHA}

// statusCapture is the arguments of the primary's live status-get capture.
func statusCapture(t *testing.T) json.RawMessage {
	t.Helper()
	return keatest.Arguments(t, keatest.StatusGet)
}

// derivedStatus is the primary's status-get capture edited by edit.
func derivedStatus(t *testing.T, edit func(arguments map[string]any)) json.RawMessage {
	t.Helper()
	return keatest.DerivedArguments(t, keatest.StatusGet, edit)
}

// errKeaRestarting is the error of a call to a Kea that is restarting.
var errKeaRestarting = errors.New("kea is restarting")

// relationshipsOf returns the HA list of arguments, status-get's arguments,
// noting what it cannot read to unhandled.
func relationshipsOf(t *testing.T, arguments json.RawMessage, unhandled noter) []relationship {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(arguments, &fields); err != nil {
		t.Fatalf("decode the status-get arguments: %v", err)
	}
	relationships, err := decodeRelationships(fields[haListField], unhandled)
	if err != nil {
		t.Fatalf("decode the HA list: %v", err)
	}
	return relationships
}

// loadBalancingStatus is the primary's status-get capture edited to be what
// one peer of a load-balancing pair reports, both peers in that state: this
// server in localRole, named localName and serving localScopes, and its
// partner in partnerRole, named partnerName.
func loadBalancingStatus(t *testing.T, localRole, localName string, localScopes []any, partnerRole, partnerName string) json.RawMessage {
	t.Helper()
	return derivedStatus(t, func(arguments map[string]any) {
		relationship := arguments[haListField].([]any)[0].(map[string]any)
		relationship["ha-mode"] = haModeLoadBalancing
		local := keatest.HAServer(t, arguments, "local")
		local["role"], local["server-name"], local["scopes"], local["state"] = localRole, localName, localScopes, haModeLoadBalancing
		partner := keatest.HAServer(t, arguments, "remote")
		partner["role"], partner["server-name"], partner["last-state"] = partnerRole, partnerName, haModeLoadBalancing
	})
}

// passiveBackupPrimary is the status-get arguments of the primary in
// passive-backup mode, for which Kea reports no remote half; it serves its
// own scope.
const passiveBackupPrimary = `{"high-availability":[{"ha-mode":"passive-backup",
  "ha-servers":{"local":{"role":"primary","scopes":["main"],"state":"passive-backup","server-name":"main",
                         "system-time":null}}}]}`

// statusObjectAt returns the object at key in arguments. Arguments without
// one there fail the test.
func statusObjectAt(t testing.TB, arguments map[string]any, key string) map[string]any {
	t.Helper()
	object, ok := arguments[key].(map[string]any)
	if !ok {
		t.Fatalf("no object at %s in the arguments", key)
	}
	return object
}
