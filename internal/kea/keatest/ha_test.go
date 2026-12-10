package keatest

import (
	"encoding/json"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/tbtest"
)

// Tests for ha.go: finding a server's half of an HA relationship, and a list
// whose relationships name no server.

// hub is status-get's arguments, decoded into maps, of a hub in two
// hot-standby relationships, each server named apart.
func hub() map[string]any {
	relationship := func(local, remote string) map[string]any {
		return map[string]any{"ha-mode": "hot-standby", "ha-servers": map[string]any{
			"local":  map[string]any{"role": "standby", "server-name": local},
			"remote": map[string]any{"role": "primary", "server-name": remote},
		}}
	}
	return map[string]any{"high-availability": []any{
		relationship("server2", "server1"),
		relationship("server4", "server3"),
	}}
}

func TestHAServerIsTheNamedHalfOfTheFirstRelationship(t *testing.T) {
	// Either half of the first relationship is found by name, and never a
	// half of another relationship: the hub's two relationships name every
	// server apart, so the wrong one shows.
	tests := []struct{ half, want string }{
		{"local", "server2"},
		{"remote", "server1"},
	}
	for _, testCase := range tests {
		t.Run(testCase.half, func(t *testing.T) {
			// Arrange
			arguments := hub()

			// Act
			server := HAServer(t, arguments, testCase.half)

			// Assert
			if got := server["server-name"]; got != testCase.want {
				t.Errorf("%s server-name = %v, want %s", testCase.half, got, testCase.want)
			}
		})
	}
}

func TestHAServerFailsTheTestWithoutThatHalf(t *testing.T) {
	// A half the arguments lack is a failed test naming the half, not a
	// panic.
	cases := map[string]struct {
		arguments func(t *testing.T) map[string]any
		half      string
	}{
		"a capture without HA": {func(t *testing.T) map[string]any {
			var arguments map[string]any
			if err := json.Unmarshal(Arguments(t, StatusGetNoHA), &arguments); err != nil {
				t.Fatalf("decode the captured arguments: %v", err)
			}
			return arguments
		}, "local"},
		"a half no relationship has": {func(*testing.T) map[string]any { return hub() }, "middle"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			arguments := testCase.arguments(t)
			recorder := &tbtest.Recording{TB: t}

			// Act
			server := HAServer(recorder, arguments, testCase.half)

			// Assert
			if len(recorder.Failures) == 0 || server != nil {
				t.Errorf("HAServer returned %v and failed %d times, want nil and a failure", server, len(recorder.Failures))
			}
		})
	}
}

func TestUnnamedRelationshipsAreTwoThatNameNoServer(t *testing.T) {
	// Two relationships with no server-name in either half are what make
	// their labels collide.

	// Arrange
	var arguments struct {
		HighAvailability []struct {
			Servers map[string]map[string]any `json:"ha-servers"`
		} `json:"high-availability"`
	}

	// Act
	err := json.Unmarshal(UnnamedRelationships(), &arguments)

	// Assert
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := len(arguments.HighAvailability); got != 2 {
		t.Errorf("%d relationships, want 2", got)
	}
	for _, relationship := range arguments.HighAvailability {
		for half, server := range relationship.Servers {
			if name, named := server["server-name"]; named {
				t.Errorf("the %s server is named %v, want no name", half, name)
			}
		}
	}
}
