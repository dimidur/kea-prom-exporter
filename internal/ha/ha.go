package ha

// Finds the HA list in a status-get reply's arguments, decodes it, and
// emits the HA metrics it reports; describes the HA metric families.
//
// One reason to change: where status-get carries the HA list, or how a
// decoded list becomes metrics.

import (
	"encoding/json"
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
)

// listKey is the key of status-get's arguments that holds the HA list.
const listKey = "high-availability"

// noter notes a state of the HA list the exporter does not know, under the
// field it came in.
type noter interface{ Note(key string) }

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
func Emit(out chan<- prometheus.Metric, arguments map[string]json.RawMessage, unhandled noter) error {
	var relationships []relationship
	if raw := arguments[listKey]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &relationships); err != nil {
			return fmt.Errorf("%s: %w", listKey, err)
		}
	}
	emitRelationships(out, relationships, unhandled)
	return nil
}
