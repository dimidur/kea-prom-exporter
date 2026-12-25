package collect

import (
	"errors"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for subnet_config_reader.go: subnet identity read out of Kea's whole
// configuration when its hash says it changed.

func TestTheConfigReaderReadsTheConfigurationWhenItsHashIsNotTheCachedOne(t *testing.T) {
	// Without the subnet_cmds hook, config-get is the only source of
	// identity, so a configuration not yet read, or changed since, is read
	// whole, and its hash kept for the next check.
	tests := []struct {
		name       string
		cachedHash string
	}{
		{"nothing cached", ""},
		{"another hash cached", otherConfigHash},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			recorder := newOutcomeRecorder(kea, subnetCommands)

			// Act
			read, err := subnetConfigReader{}.read(t.Context(), recorder, testCase.cachedHash)

			// Assert
			if err != nil || read.state != subnetReadDone || read.hash != capturedConfigHash {
				t.Fatalf("read = state %v, hash %q, %v; want done, %q, nil", read.state, read.hash, err, capturedConfigHash)
			}
			if ids := idsOf(read.subnets); !slices.Equal(ids, []uint32{1, 2, 3, 4}) {
				t.Errorf("read subnets %v, want 1, 2, 3, 4", ids)
			}
			if sent, want := kea.Commands(), []string{cmdConfigHashGet, cmdConfigGet}; !slices.Equal(sent, want) {
				t.Errorf("sent %q, want %q", sent, want)
			}
		})
	}
}

func TestTheConfigReaderSendsOnlyTheHashCheckWhileTheHashIsTheCachedOne(t *testing.T) {
	// config-get returns Kea's whole configuration, secrets included, and
	// can be large; while the hash shows nothing changed it must not be
	// sent at all.

	// Arrange
	kea := newSubnetKea(t)
	recorder := newOutcomeRecorder(kea, subnetCommands)

	// Act
	read, err := subnetConfigReader{}.read(t.Context(), recorder, capturedConfigHash)

	// Assert
	if err != nil || read.state != subnetReadUnchanged || read.subnets != nil {
		t.Errorf("read = %+v, %v; want unchanged with no subnets, nil", read, err)
	}
	if sent := kea.Commands(); !slices.Equal(sent, []string{cmdConfigHashGet}) {
		t.Errorf("sent %q, want config-hash-get alone", sent)
	}
}

func TestAConfigReadThatFailsEndsWithItsFailureRecorded(t *testing.T) {
	// Whichever of its commands fails, the read ends with that failure and
	// the round sees it on that command: kea_command_up names it, and the
	// cached identity, if any, is reported as stale.
	refusal := errors.New("refused")
	dropHash := func(arguments map[string]any) { delete(arguments, "hash") }
	tests := []struct {
		name    string
		command string
		capture string
		edit    func(arguments map[string]any)
		refused error
		want    error
	}{
		{"config-hash-get refused", cmdConfigHashGet, keatest.ConfigHashGet321, unedited, refusal, refusal},
		{"config-hash-get without a hash", cmdConfigHashGet, keatest.ConfigHashGet321, dropHash, nil, errNoConfigHash},
		{"config-get refused", cmdConfigGet, keatest.ConfigGet321, unedited, refusal, refusal},
		{"config-get without a hash", cmdConfigGet, keatest.ConfigGet321, dropHash, nil, errNoConfigHash},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			kea.Replies[testCase.command] = keatest.DerivedArguments(t, testCase.capture, testCase.edit)
			kea.Errs = map[string]error{testCase.command: testCase.refused}
			recorder := newOutcomeRecorder(kea, subnetCommands)

			// Act
			read, err := subnetConfigReader{}.read(t.Context(), recorder, "")

			// Assert
			if !errors.Is(err, testCase.want) || read.state != 0 || read.subnets != nil {
				t.Errorf("read = %+v, %v; want nothing, %v", read, err, testCase.want)
			}
			if outcome := recorder.outcome(testCase.command); !outcome.metricsMissing() || !errors.Is(outcome.err, testCase.want) {
				t.Errorf("%s went %+v, want failed with %v", testCase.command, outcome, testCase.want)
			}
		})
	}
}
