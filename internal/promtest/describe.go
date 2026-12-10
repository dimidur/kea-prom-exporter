package promtest

// Reading what collectors describe: the names of the families they send.
//
// One reason to change: how a descriptor's family name is read.

import (
	"regexp"
	"strconv"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// quotedFQName finds a family's name in a descriptor's text, the only place a
// Desc exposes it, quoted as Go quotes a string.
var quotedFQName = regexp.MustCompile(`fqName: ("(?:[^"\\]|\\.)*")`)

// DescribedNames runs Describe on each source in turn and returns the name of
// every family described, in the order sent. A descriptor that carries an
// error, or has no family name to read, fails the test; it does so only once
// every source's Describe has returned, so none is left blocked on the
// channel.
func DescribedNames(t testing.TB, sources ...prometheus.Collector) []string {
	t.Helper()
	described := drain(func(out chan<- *prometheus.Desc) {
		for _, source := range sources {
			source.Describe(out)
		}
	})
	var names, unusable []string
	for _, desc := range described {
		text := desc.String()
		name := familyName(text)
		if desc.Err() != nil || name == "" {
			unusable = append(unusable, text)
			continue
		}
		names = append(names, name)
	}
	if len(unusable) > 0 {
		t.Fatalf("descriptors with an error or no family name: %q", unusable)
		return nil
	}
	return names
}

// familyName is the family name in a descriptor's text, or "" when the text
// holds none.
func familyName(text string) string {
	match := quotedFQName.FindStringSubmatch(text)
	if match == nil {
		return ""
	}
	// Unquote cannot fail on what the pattern matched from %q's output.
	name, _ := strconv.Unquote(match[1])
	return name
}
