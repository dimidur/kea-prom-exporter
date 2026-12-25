package collect

// How the keys of a subnet's user-context become label names, and their
// values label values.
//
// One reason to change: how user-context keys and values become labels.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// contextLabelPrefix starts the name of every label a user-context key is
// exported as.
const contextLabelPrefix = "context_"

// contextLabel is one user-context key exported as a label, and the label's
// name.
type contextLabel struct {
	key  string
	name string
}

// contextLabels are the user-context keys exported as labels, in key order.
// The zero value exports none.
type contextLabels []contextLabel

// labelRename is a user-context key exported as a label not named
// context_ followed by the key, and the label it is exported as.
type labelRename struct {
	key   string
	label string
}

// newContextLabels returns keys as the labels they are exported as, in key
// order, a key given more than once exported once, and the keys whose label
// is not named context_ followed by the key. A key's name is context_
// followed by the key with each character a label name cannot hold
// replaced by an underscore. A key whose name no other key's shares takes
// it; keys whose names come out alike each take that name with the suffix
// _conflict and a number, as kube-state-metrics names such labels, counted
// from 1 in key order and skipping any name another key has.
func newContextLabels(keys []string) (contextLabels, []labelRename) {
	unique := slices.Compact(slices.Sorted(slices.Values(keys)))
	sharing := map[string]int{}
	for _, key := range unique {
		sharing[contextLabelName(key)]++
	}
	taken := map[string]bool{}
	for name, sharers := range sharing {
		if sharers == 1 {
			taken[name] = true
		}
	}
	labels := make(contextLabels, 0, len(unique))
	numbered := map[string]int{}
	for _, key := range unique {
		name := contextLabelName(key)
		if sharing[name] > 1 {
			name = nextConflictName(name, numbered, taken)
		}
		labels = append(labels, contextLabel{key: key, name: name})
	}
	var renames []labelRename
	for _, label := range labels {
		if label.name != contextLabelPrefix+label.key {
			renames = append(renames, labelRename{key: label.key, label: label.name})
		}
	}
	return labels, renames
}

// contextLabelName returns context_ followed by key, with each character a
// label name cannot hold replaced by an underscore.
func contextLabelName(key string) string {
	return contextLabelPrefix + strings.Map(labelNameChar, key)
}

// labelNameChar returns char when a label name can hold it, and an
// underscore otherwise.
func labelNameChar(char rune) rune {
	if char == '_' || char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' {
		return char
	}
	return '_'
}

// nextConflictName returns name followed by _conflict and the next number
// numbered has not given name, skipping any result taken holds, and records
// both the number in numbered and the result in taken.
func nextConflictName(name string, numbered map[string]int, taken map[string]bool) string {
	for {
		numbered[name]++
		conflict := fmt.Sprintf("%s_conflict%d", name, numbered[name])
		if !taken[conflict] {
			taken[conflict] = true
			return conflict
		}
	}
}

// names returns the name of each label, in order.
func (l contextLabels) names() []string {
	names := make([]string, 0, len(l))
	for _, label := range l {
		names = append(names, label.name)
	}
	return names
}

// values returns the value of each label, in order, read from context, a
// subnet's user-context: a string as it is, a number or a boolean as Kea
// wrote it, and empty for a key context lacks or whose value is none of
// these.
func (l contextLabels) values(context map[string]json.RawMessage) []string {
	values := make([]string, 0, len(l))
	for _, label := range l {
		values = append(values, contextValue(context[label.key]))
	}
	return values
}

// contextValue returns raw, a JSON value, as a label value: a string as it
// is, a number or a boolean as written, and empty for anything else.
func contextValue(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	switch first := raw[0]; {
	case first == '"':
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return ""
		}
		return text
	case first == '-' || first >= '0' && first <= '9':
		return string(raw)
	case string(raw) == "true" || string(raw) == "false":
		return string(raw)
	default:
		return ""
	}
}
