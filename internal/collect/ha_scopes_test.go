package collect

import (
	"slices"
	"testing"
)

// Tests for ha_scopes.go: which scopes a relationship's scope series cover.

func TestOnlyAPrimaryOrSecondaryOwnsAScope(t *testing.T) {
	// Kea gives a primary and a secondary a scope of their own name, and a
	// standby or a backup none.
	tests := []struct {
		name, role string
		want       bool
	}{
		{"primary", "primary", true},
		{"secondary", "secondary", true},
		{"standby", "standby", false},
		{"backup", "backup", false},
		{"no role", "", false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			role := testCase.role

			// Act
			got := ownsScope(role)

			// Assert
			if got != testCase.want {
				t.Errorf("ownsScope(%q) = %v, want %v", role, got, testCase.want)
			}
		})
	}
}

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
