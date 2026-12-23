package collect

import (
	"slices"
	"testing"
)

// Tests for ha_scopes.go: which scopes a relationship's servers own, the
// primary's first, and which a peer could serve.

// pair returns a relationship between a local server and, when partnerName
// is not empty, a partner, each with the name and role given.
func pair(localName, localRole, partnerName, partnerRole string) relationship {
	var reported relationship
	reported.HAServers.Local = localServer{ServerName: localName, Role: localRole}
	if partnerName != "" {
		reported.HAServers.Remote = &partnerServer{ServerName: partnerName, Role: partnerRole}
	}
	return reported
}

func TestScopeOwnerNamesAreThePrimaryThenTheSecondary(t *testing.T) {
	// Kea gives a primary and a secondary a scope of their own name, and a
	// standby or a backup none; its peers are ordered the primary first,
	// whichever half each is.
	tests := []struct {
		name     string
		reported relationship
		want     [len(scopeOwningRoles)]string
	}{
		{"a local primary and a partner secondary", pair("a", "primary", "b", "secondary"), [...]string{"a", "b"}},
		{"a local secondary and a partner primary", pair("b", "secondary", "a", "primary"), [...]string{"a", "b"}},
		{"a primary and a standby", pair("a", "primary", "b", "standby"), [...]string{"a", ""}},
		{"a standby and a primary", pair("b", "standby", "a", "primary"), [...]string{"a", ""}},
		{"a backup with no partner", pair("x", "backup", "", ""), [...]string{"", ""}},
		{"a primary with no partner", pair("a", "primary", "", ""), [...]string{"a", ""}},
		{"no role", pair("x", "", "y", ""), [...]string{"", ""}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			reported := testCase.reported

			// Act
			got := reported.scopeOwnerNames()

			// Assert
			if got != testCase.want {
				t.Errorf("scopeOwnerNames() = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestScopeCandidatesAreTheOwnersAndEveryReportedName(t *testing.T) {
	// A peer could serve the scope of each primary or secondary, and any
	// other name Kea reports in either half's list. An empty name is not a
	// scope, and a name given twice is one candidate.
	tests := []struct {
		name                       string
		reported                   relationship
		localScopes, partnerScopes []string
		want                       []string
	}{
		{"a hot-standby primary", pair("a", "primary", "b", "standby"), nil, nil, []string{"a"}},
		{"a hot-standby standby", pair("b", "standby", "a", "primary"), nil, nil, []string{"a"}},
		{"a load-balancing pair", pair("b", "secondary", "a", "primary"), nil, nil, []string{"a", "b"}},
		{"a backup with no partner", pair("x", "backup", "", ""), nil, nil, []string{}},
		{"a reported name beside the owner", pair("a", "primary", "b", "standby"), []string{"a", "c"}, nil, []string{"a", "c"}},
		{"a name in both lists and twice in one", pair("a", "primary", "b", "standby"), []string{"c", "c"}, []string{"c"}, []string{"a", "c"}},
		{"an empty name", pair("a", "primary", "b", "standby"), nil, []string{""}, []string{"a"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			reported := testCase.reported

			// Act
			got := reported.scopeCandidates(testCase.localScopes, testCase.partnerScopes)

			// Assert
			if !slices.Equal(got, testCase.want) {
				t.Errorf("scopeCandidates(%q, %q) = %q, want %q", testCase.localScopes, testCase.partnerScopes, got, testCase.want)
			}
		})
	}
}
