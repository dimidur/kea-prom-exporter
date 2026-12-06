package ha

// What the HA reading offers the status-get part: the HA families, and the
// metrics the HA list of a reply yields.
//
// One reason to change: what the status-get part hands the HA reading, or
// gets back from it.

import (
	"encoding/json"
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
)

// listKey is the key of status-get's arguments that holds the HA list.
const listKey = "high-availability"

// Noter notes a state of the HA list the exporter does not know, under the
// field it came in.
type Noter interface{ Note(key string) }

// Describe sends every HA metric family.
func Describe(out chan<- *prometheus.Desc) {
	for _, family := range families {
		out <- family
	}
}

// Emit sends the HA metrics that the HA list in arguments, the arguments of a
// status-get reply, reports. A missing or null list is no relationship, which
// is how Kea reports a daemon without the HA hook. A list that does not
// decode is returned as an error, and no HA metric is sent. A state the
// exporter does not know is exported and noted to unhandled.
func Emit(out chan<- prometheus.Metric, arguments map[string]json.RawMessage, unhandled Noter) error {
	var relationships []relationship
	if raw := arguments[listKey]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &relationships); err != nil {
			return fmt.Errorf("%s: %w", listKey, err)
		}
	}
	emitReported(out, relationships, unhandled)
	return nil
}
