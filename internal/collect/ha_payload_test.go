package collect

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for ha_payload.go: the shape of the HA list, and how it is decoded.

func TestThePartnersUntypedFieldsAreKeptAsRawFieldsByName(t *testing.T) {
	// The fields a typed field does not take, the counts and the skew among
	// them, are each kept raw under its name, to be read on its own; those a
	// typed field takes still decode into it, and are not kept twice. Kea
	// reports the partner down here, so each count has a value of its own.

	// Arrange
	var arguments map[string]json.RawMessage
	if err := json.Unmarshal(keatest.Arguments(t, keatest.StatusGetPartnerDown), &arguments); err != nil {
		t.Fatalf("decode the capture's arguments: %v", err)
	}
	wantRawFields := map[string]string{
		"analyzed-packets":     "14",
		"clock-skew":           "null",
		"connecting-clients":   "11",
		"system-time":          "null",
		"unacked-clients":      "11",
		"unacked-clients-left": "0",
	}

	// Act
	relationships, err := decodeRelationships(arguments[haListField])

	// Assert
	if err != nil || len(relationships) != 1 {
		t.Fatalf("decoded %d relationships, error %v, want 1 and none", len(relationships), err)
	}
	partner := relationships[0].HAServers.Remote
	if partner == nil {
		t.Fatal("decoded no remote half, want the capture's")
	}
	rawFields := map[string]string{}
	for name, raw := range partner.RawFields {
		rawFields[name] = string(raw)
	}
	if !maps.Equal(rawFields, wantRawFields) {
		t.Errorf("RawFields = %v, want %v", rawFields, wantRawFields)
	}
	if partner.Age != 73 || !partner.CommunicationInterrupted || !partner.InTouch || partner.LastState != "unavailable" ||
		partner.Role != "primary" || partner.ServerName != "kea-primary" {
		t.Errorf("typed fields = %+v, want the capture's", *partner)
	}
	var notes KeyCounter
	if scopes, read := partner.lastScopes(&notes); !read || !slices.Equal(scopes, []string{"kea-primary"}) {
		t.Errorf("last scopes = %q, read %v, want kea-primary", scopes, read)
	}
}
