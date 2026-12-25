package collect

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for subnet_list_reader.go: subnet identity read from subnet4-list
// alone.

// unedited is the edit that leaves a capture as Kea sent it.
func unedited(map[string]any) {}

func TestTheListReaderReadsEverySubnetFromSubnet4ListAlone(t *testing.T) {
	// Without user-context wanted, subnet4-list says all there is: one
	// command, every subnet with its network, read whole every time since it
	// carries no hash, so a cached hash must not stop it.

	// Arrange
	kea := newSubnetKea(t)
	recorder := newOutcomeRecorder(kea, subnetCommands)

	// Act
	read, err := subnetListReader{}.read(t.Context(), recorder, capturedConfigHash)

	// Assert
	if err != nil || read.state != subnetReadDone || read.hash != "" {
		t.Fatalf("read = state %v, hash %q, %v; want done, no hash, nil", read.state, read.hash, err)
	}
	want := []subnetView{
		{1, "192.0.2.0/24", "", nil},
		{2, "198.18.0.0/20", "", nil},
		{3, "203.0.113.0/26", "compat-net", nil},
		{4, "203.0.113.64/26", "compat-net", nil},
	}
	if views := viewsOf(t, read.subnets); !reflect.DeepEqual(views, want) {
		t.Errorf("read %+v, want %+v", views, want)
	}
	if sent := kea.Commands(); !slices.Equal(sent, []string{cmdSubnet4List}) {
		t.Errorf("sent %q, want subnet4-list alone", sent)
	}
}

func TestAListReadThatFailsEndsWithItsFailureRecorded(t *testing.T) {
	// A failed subnet4-list must reach the round, so that kea_command_up
	// shows it and the cached identity, if any, is reported as stale; a read
	// that swallowed it would report a failed refresh as a good one.
	refusal := errors.New("refused")
	tests := []struct {
		name    string
		edit    func(arguments map[string]any)
		refused error
		want    error
	}{
		{"refused", unedited, refusal, refusal},
		{"a reply that cannot be read", dropFromFirstSubnet("id", "subnets"), nil, errSubnetWithoutIdentity},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			kea.Replies[cmdSubnet4List] = keatest.DerivedArguments(t, keatest.Subnet4List321, testCase.edit)
			kea.Errs = map[string]error{cmdSubnet4List: testCase.refused}
			recorder := newOutcomeRecorder(kea, subnetCommands)

			// Act
			read, err := subnetListReader{}.read(t.Context(), recorder, "")

			// Assert
			if !errors.Is(err, testCase.want) || read.state != 0 || read.subnets != nil {
				t.Errorf("read = %+v, %v; want nothing, %v", read, err, testCase.want)
			}
			if outcome := recorder.outcome(cmdSubnet4List); !outcome.metricsMissing() || !errors.Is(outcome.err, testCase.want) {
				t.Errorf("subnet4-list went %+v, want failed with %v", outcome, testCase.want)
			}
		})
	}
}
