package collect

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for subnet_labels.go: user-context keys as label names, and their
// values as label values.

func TestAUserContextKeyIsExportedAsAValidLabelOfItsOwn(t *testing.T) {
	// Keys are the user's, and any string: each becomes a valid label name,
	// keys that come out alike get names of their own however many there
	// are, a numbered name is never one another key has, and the same keys
	// always give the same names whatever order they are given in, so a
	// dashboard's labels do not move between restarts. Every key not named
	// context_<key> is reported, so the user can find its label.
	tests := []struct {
		name        string
		keys        []string
		wantLabels  contextLabels
		wantRenamed []labelRename
	}{
		{"a valid key", []string{"site"}, contextLabels{{"site", "context_site"}}, nil},
		{"keys in key order", []string{"vlan", "site"}, contextLabels{{"site", "context_site"}, {"vlan", "context_vlan"}}, nil},
		{"a key given twice", []string{"site", "site"}, contextLabels{{"site", "context_site"}}, nil},
		{"a key a label name cannot hold", []string{"rack-id"}, contextLabels{{"rack-id", "context_rack_id"}},
			[]labelRename{{"rack-id", "context_rack_id"}}},
		{"a character of more than one byte", []string{"café"}, contextLabels{{"café", "context_caf_"}},
			[]labelRename{{"café", "context_caf_"}}},
		{"two keys that come out alike", []string{"rack.id", "rack-id"},
			contextLabels{{"rack-id", "context_rack_id_conflict1"}, {"rack.id", "context_rack_id_conflict2"}},
			[]labelRename{{"rack-id", "context_rack_id_conflict1"}, {"rack.id", "context_rack_id_conflict2"}}},
		{"three keys that come out alike", []string{"a-b", "a.b", "a/b"},
			contextLabels{{"a-b", "context_a_b_conflict1"}, {"a.b", "context_a_b_conflict2"}, {"a/b", "context_a_b_conflict3"}},
			[]labelRename{{"a-b", "context_a_b_conflict1"}, {"a.b", "context_a_b_conflict2"}, {"a/b", "context_a_b_conflict3"}}},
		{"a numbered name a key sorted first has", []string{"a b_conflict1", "a-b", "a.b"},
			contextLabels{{"a b_conflict1", "context_a_b_conflict1"}, {"a-b", "context_a_b_conflict2"}, {"a.b", "context_a_b_conflict3"}},
			[]labelRename{{"a b_conflict1", "context_a_b_conflict1"}, {"a-b", "context_a_b_conflict2"}, {"a.b", "context_a_b_conflict3"}}},
		{"a numbered name a key sorted last is named", []string{"a-b", "a.b", "a_b_conflict1"},
			contextLabels{{"a-b", "context_a_b_conflict2"}, {"a.b", "context_a_b_conflict3"}, {"a_b_conflict1", "context_a_b_conflict1"}},
			[]labelRename{{"a-b", "context_a_b_conflict2"}, {"a.b", "context_a_b_conflict3"}}},
		{"two groups, one named as the other's first conflict", []string{"x.y_conflict1", "x.y", "x-y_conflict1", "x-y"},
			contextLabels{
				{"x-y", "context_x_y_conflict1"}, {"x-y_conflict1", "context_x_y_conflict1_conflict1"},
				{"x.y", "context_x_y_conflict2"}, {"x.y_conflict1", "context_x_y_conflict1_conflict2"},
			},
			[]labelRename{
				{"x-y", "context_x_y_conflict1"}, {"x-y_conflict1", "context_x_y_conflict1_conflict1"},
				{"x.y", "context_x_y_conflict2"}, {"x.y_conflict1", "context_x_y_conflict1_conflict2"},
			}},
		{"no keys", nil, contextLabels{}, nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			keys := slices.Clone(testCase.keys)

			// Act
			labels, renamed := newContextLabels(keys)

			// Assert
			if !reflect.DeepEqual(labels, testCase.wantLabels) || !reflect.DeepEqual(renamed, testCase.wantRenamed) {
				t.Errorf("newContextLabels(%q) = %v, renaming %v; want %v, renaming %v",
					testCase.keys, labels, renamed, testCase.wantLabels, testCase.wantRenamed)
			}
		})
	}
}

func TestAUserContextValueIsALabelValueOnlyWhenItIsAStringANumberOrABoolean(t *testing.T) {
	// A label value is one string: a string, a number or a boolean has one
	// way to be written, so a flag such as "dmz": true labels its subnets,
	// and Kea's own text of a number is kept; an object or a list has none
	// the user chose, so it is left empty rather than exported in a form a
	// join could not match, as is null, which holds no value, and a key the
	// subnet lacks.
	tests := []struct {
		name  string
		key   string
		value json.RawMessage
		want  string
	}{
		{"a string", "site", json.RawMessage(`"lab"`), "lab"},
		{"an escaped string", "site", json.RawMessage(`"rack \"7\""`), `rack "7"`},
		{"an integer", "vlan", json.RawMessage(`30`), "30"},
		{"a negative fraction", "offset", json.RawMessage(`-0.25`), "-0.25"},
		{"an object", "owner", json.RawMessage(`{"team": "compat"}`), ""},
		{"a list", "tags", json.RawMessage(`["a"]`), ""},
		{"true", "dmz", json.RawMessage(`true`), "true"},
		{"false", "dmz", json.RawMessage(`false`), "false"},
		{"null", "note", json.RawMessage(`null`), ""},
		{"a string, deliberately not valid JSON", "site", json.RawMessage(`"lab`), ""},
		{"a key the subnet lacks", "site", nil, ""},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			labels, _ := newContextLabels([]string{testCase.key})
			context := map[string]json.RawMessage{}
			if testCase.value != nil {
				context[testCase.key] = testCase.value
			}

			// Act
			values := labels.values(context)

			// Assert
			if !slices.Equal(values, []string{testCase.want}) {
				t.Errorf("values = %q, want [%q]", values, testCase.want)
			}
		})
	}
}

func TestACapturedSubnetsUserContextGivesItsLabelValuesInLabelOrder(t *testing.T) {
	// The values line up with the label names, whatever order the keys and
	// Kea's user-context are in; a value under the wrong name would label a
	// subnet with another key's value.

	// Arrange
	detail, err := readSubnetDetail(keatest.Arguments(t, keatest.Subnet4Get321))
	if err != nil {
		t.Fatalf("readSubnetDetail: %v", err)
	}
	labels, _ := newContextLabels([]string{"vlan", "owner", "site", "absent"})

	// Act
	names, values := labels.names(), labels.values(detail.subnet.context)

	// Assert
	wantNames := []string{"context_absent", "context_owner", "context_site", "context_vlan"}
	if wantValues := []string{"", "", "lab", "30"}; !slices.Equal(names, wantNames) || !slices.Equal(values, wantValues) {
		t.Errorf("labels %q = %q, want %q = %q", names, values, wantNames, wantValues)
	}
}
