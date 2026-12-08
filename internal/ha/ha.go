package ha

// The package's entry points: finds the HA list in a status-get reply's
// arguments and decodes it for emit.go; Describe sends metrics.go's families.
//
// One reason to change: where status-get carries the HA list.

import (
	"encoding/json"
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
)

// listKey is the key of status-get's arguments that holds the HA list.
const listKey = "high-availability"

// noter notes what the exporter cannot read in the HA list: a state it does
// not know, or a value of the wrong type, under the field it came in.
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
// exporter does not know is exported and noted to unhandled; a value of the
// wrong type in a field read on its own costs only its series and is noted
// to unhandled.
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
