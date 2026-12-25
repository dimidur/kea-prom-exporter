package collect

import (
	"slices"
	"testing"
)

// Tests for subnet_reader.go: what every way of reading subnet identity
// provides, whichever way it reads.

func TestEachWayOfReadingDeclaresTheCommandsAWholeReadSends(t *testing.T) {
	// A way's commands are what its scraper declares, each with a health
	// series from the first round; a command a read sends undeclared is not
	// sent at all and fails the read, and one declared that no read sends
	// has a series that can never fail. A whole read, with nothing cached,
	// sends every command its way may send: the reader's own, and the
	// subnet4-get calls it leaves as the read's calls, sent here as the
	// round's turns send them.
	tests := []struct {
		name   string
		reader subnetReader
	}{
		{"subnet4-list", subnetListReader{}},
		{"subnet4-list and subnet4-get", &subnetDetailReader{}},
		{"config-get", subnetConfigReader{}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			declared := testCase.reader.commands()
			recorder := newOutcomeRecorder(kea, declared)

			// Act
			read, err := testCase.reader.read(t.Context(), recorder, "")
			if err == nil {
				_, err = sendCalls(t.Context(), recorder, read, len(detailedSubnets))
			}

			// Assert
			sent := slices.Compact(slices.Sorted(slices.Values(kea.Commands())))
			want := slices.Sorted(slices.Values(declared))
			if err != nil || !slices.Equal(sent, want) {
				t.Errorf("a whole read sent %q, %v; want every command it declares, %q, nil", sent, err, want)
			}
		})
	}
}
