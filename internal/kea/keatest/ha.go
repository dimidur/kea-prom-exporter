package keatest

// Status-get's HA list: finding a server's half of a relationship, and a
// list no configuration Kea accepts would produce.
//
// One reason to change: the shape of status-get's HA list.

import (
	"encoding/json"
	"testing"
)

// UnnamedRelationships is status-get's arguments with two hot-standby
// relationships in which no server is named. Kea refuses a configuration that
// would produce it.
func UnnamedRelationships() json.RawMessage {
	return json.RawMessage(`{"high-availability":[
	  {"ha-mode":"hot-standby","ha-servers":{"local":{"role":"primary","state":"hot-standby"},
	   "remote":{"age":1,"communication-interrupted":false,"in-touch":true}}},
	  {"ha-mode":"hot-standby","ha-servers":{"local":{"role":"primary","state":"waiting"},
	   "remote":{"age":2,"communication-interrupted":false,"in-touch":true}}}]}`)
}

// HAServer is one half, "local" or "remote", of the first HA relationship in
// arguments, status-get's arguments decoded into maps. Arguments without
// that half fail the test.
func HAServer(t testing.TB, arguments map[string]any, half string) map[string]any {
	t.Helper()
	if relationships, _ := arguments["high-availability"].([]any); len(relationships) > 0 {
		first, _ := relationships[0].(map[string]any)
		servers, _ := first["ha-servers"].(map[string]any)
		if server, ok := servers[half].(map[string]any); ok {
			return server
		}
	}
	t.Fatalf("no %s half in the first HA relationship", half)
	return nil
}
