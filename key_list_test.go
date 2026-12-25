package main

import (
	"slices"
	"testing"
)

// Tests for key_list.go: which keys a key list flag holds.

func TestAKeyListHoldsTheKeysListed(t *testing.T) {
	// Each key is one label of kea_dhcp4_subnet_info, so a key no one meant,
	// an empty one from a doubled or trailing comma or one with the space
	// after a comma, would export a label nobody asked for, and the keys
	// held before are replaced, not added to, so the environment and the
	// command line do not mix. String prints the keys held for --help and
	// for a problem that names the value kept.
	tests := []struct {
		name      string
		value     string
		want      []string
		wantPrint string
	}{
		{"one key", "site", []string{"site"}, "site"},
		{"keys in the order listed", "vlan,site", []string{"vlan", "site"}, "vlan,site"},
		{"spaces around keys", " site , vlan ", []string{"site", "vlan"}, "site,vlan"},
		{"an empty key between two", "site,,vlan", []string{"site", "vlan"}, "site,vlan"},
		{"a trailing comma", "site,", []string{"site"}, "site"},
		{"a key of spaces", "site,  ,vlan", []string{"site", "vlan"}, "site,vlan"},
		{"a space within a key", "rack id", []string{"rack id"}, "rack id"},
		{"no keys", "", nil, ""},
		{"commas alone", ",,", nil, ""},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			held := keyList{"held", "before"}

			// Act
			err := held.Set(testCase.value)

			// Assert
			if err != nil {
				t.Fatalf("Set(%q) = %v, want nil", testCase.value, err)
			}
			if !slices.Equal(held, testCase.want) || held.String() != testCase.wantPrint {
				t.Errorf("held %q, printed %q; want %q, %q", []string(held), held.String(), testCase.want, testCase.wantPrint)
			}
		})
	}
}
