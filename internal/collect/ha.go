package collect

// Finding the HA list in a status-get reply's arguments, sending what it
// reports, and returning its relationships.
//
// One reason to change: where status-get carries the HA list.

import (
	"encoding/json"
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
)

// haListField is the key of status-get's arguments that holds the HA list.
const haListField = "high-availability"

// emitHA sends the HA metrics that the HA list in arguments, the arguments of
// a status-get reply, reports, and returns the list's relationships. A
// missing or null list is no relationship, which is how Kea reports a daemon
// without the HA hook. A list that does not decode is returned as an error
// that names the list, and no HA metric is sent. A state the exporter does
// not know is exported and noted to unhandled; a value of the wrong type in
// a field read on its own costs only its series and is noted to unhandled.
func emitHA(out chan<- prometheus.Metric, arguments map[string]json.RawMessage, unhandled noter) ([]relationship, error) {
	relationships, err := decodeRelationships(arguments[haListField], unhandled)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", haListField, err)
	}
	emitRelationships(out, relationships, unhandled)
	return relationships, nil
}
