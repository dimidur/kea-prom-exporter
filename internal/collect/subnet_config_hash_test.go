package collect

import (
	"errors"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for subnet_config_hash.go: whether Kea's configuration is still the
// one the cached subnet identity was read from.

func TestTheConfigurationIsUnchangedOnlyWhenItsHashIsTheCachedOne(t *testing.T) {
	// The hash decides whether identity is read again: a match read as a
	// change costs a needless read of every subnet, and a change read as a
	// match leaves the export on an old configuration until the next change.
	// Nothing cached, an empty cached hash, must never match.
	tests := []struct {
		name          string
		cachedHash    string
		wantUnchanged bool
	}{
		{"the cached hash", capturedConfigHash, true},
		{"another hash", otherConfigHash, false},
		{"nothing cached", "", false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			recorder := newOutcomeRecorder(kea, subnetCommands)

			// Act
			hash, unchanged, err := readConfigHash(t.Context(), recorder, testCase.cachedHash)

			// Assert
			if err != nil || hash != capturedConfigHash || unchanged != testCase.wantUnchanged {
				t.Errorf("readConfigHash = %q, %v, %v; want %q, %v, nil", hash, unchanged, err,
					capturedConfigHash, testCase.wantUnchanged)
			}
			if sent := kea.Commands(); !slices.Equal(sent, []string{cmdConfigHashGet}) {
				t.Errorf("sent %q, want config-hash-get alone", sent)
			}
		})
	}
}

func TestAnEmptyHashFromKeaNeverMatchesAnEmptyCachedHash(t *testing.T) {
	// An empty cached hash means nothing is cached; a reply with an empty
	// hash taken as matching it would report a configuration never read as
	// unchanged, and nothing would ever be read. The reply fails instead.
	// Kea sends no such reply: it is derived from the capture.

	// Arrange
	kea := newSubnetKea(t)
	kea.Replies[cmdConfigHashGet] = keatest.DerivedArguments(t, keatest.ConfigHashGet321, func(arguments map[string]any) {
		arguments["hash"] = ""
	})
	recorder := newOutcomeRecorder(kea, subnetCommands)

	// Act
	_, unchanged, err := readConfigHash(t.Context(), recorder, "")

	// Assert
	if unchanged || !errors.Is(err, errNoConfigHash) {
		t.Errorf("readConfigHash = unchanged %v, %v; want false, errNoConfigHash", unchanged, err)
	}
	if outcome := recorder.outcome(cmdConfigHashGet); !outcome.metricsMissing() || !errors.Is(outcome.err, errNoConfigHash) {
		t.Errorf("config-hash-get went %+v, want failed with errNoConfigHash", outcome)
	}
}
