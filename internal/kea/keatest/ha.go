package keatest

// Finding a server's half of an HA relationship in status-get's arguments.
//
// One reason to change: the shape of status-get's HA list.

import "testing"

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
