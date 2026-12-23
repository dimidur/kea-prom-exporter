package collect

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/collect/collecttest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for ha_payload.go: the shape of the HA list, how it is decoded, and
// the accessors over it.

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
	relationships, err := decodeRelationships(arguments[haListField], &collecttest.KeyRecorder{})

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
	if scopes, read := partner.lastScopes(); !read || !slices.Equal(scopes, []string{"kea-primary"}) {
		t.Errorf("last scopes = %q, read %v, want kea-primary", scopes, read)
	}
}

func TestEachScopeListIsReadOnceAsTheListIsDecoded(t *testing.T) {
	// Each half's scope list is read when the HA list is decoded, and only
	// then, so a list of the wrong type is noted once, under its path,
	// whatever reads the scopes after. A list left out, or null, is not
	// read and not noted, as Kea leaves a value out.
	tests := []struct {
		name                   string
		local, partner         any
		wantLocal, wantPartner []string
		localRead, partnerRead bool
		wantNoted              []string
	}{
		{"both read", []any{"a"}, []any{"b"}, []string{"a"}, []string{"b"}, true, true, nil},
		{"both left out", nil, nil, nil, nil, false, false, nil},
		{"the local list of the wrong type", "a", []any{"b"}, nil, []string{"b"}, false, true,
			[]string{"high-availability.ha-servers.local.scopes"}},
		{"the partner's list of the wrong type", []any{"a"}, 7, []string{"a"}, nil, true, false,
			[]string{"high-availability.ha-servers.remote.last-scopes"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			arguments := derivedStatus(t, func(arguments map[string]any) {
				keatest.HAServer(t, arguments, "local")["scopes"] = testCase.local
				keatest.HAServer(t, arguments, "remote")["last-scopes"] = testCase.partner
			})
			var notes collecttest.KeyRecorder

			// Act
			relationships := relationshipsOf(t, arguments, &notes)

			// Assert
			if len(relationships) != 1 {
				t.Fatalf("decoded %d relationships, want 1", len(relationships))
			}
			local := relationships[0].HAServers.Local
			partnerScopes, partnerRead := relationships[0].HAServers.Remote.lastScopes()
			if !slices.Equal(local.served, testCase.wantLocal) || local.servedRead != testCase.localRead ||
				!slices.Equal(partnerScopes, testCase.wantPartner) || partnerRead != testCase.partnerRead {
				t.Errorf("local %q read %v, partner %q read %v; want %q %v, %q %v", local.served, local.servedRead,
					partnerScopes, partnerRead, testCase.wantLocal, testCase.localRead, testCase.wantPartner, testCase.partnerRead)
			}
			if !slices.Equal(notes.Keys, testCase.wantNoted) {
				t.Errorf("noted %q, want %q", notes.Keys, testCase.wantNoted)
			}
		})
	}
}

func TestAMissingPartnerHasNoLastScopes(t *testing.T) {
	// Kea omits the remote half on a backup server, and a partner that is not
	// there has no scopes to have served.

	// Arrange
	var partner *partnerServer

	// Act
	scopes, read := partner.lastScopes()

	// Assert
	if read || scopes != nil {
		t.Errorf("lastScopes() = %q, %v for a missing partner, want none", scopes, read)
	}
}

func TestAMissingPartnerHasNoCurrentRecord(t *testing.T) {
	// Kea omits the remote half on a backup server, and a partner that is not
	// there has no record to be current.

	// Arrange
	var partner *partnerServer

	// Act
	got := partner.recordIsCurrent()

	// Assert
	if got {
		t.Error("recordIsCurrent() = true for a missing partner, want false")
	}
}
