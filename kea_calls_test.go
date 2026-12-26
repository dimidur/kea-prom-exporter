//go:build compat

package main

// Sending the Kea under test a command and reading its reply, for the
// compatibility check's own calls beside the exporter's, and Kea's names for
// the statistics those calls read.

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// Kea's names for statistics it keeps for each subnet, server-wide and for
// each pool of a subnet: the addresses its pools hold, those assigned, and
// the counters of addresses assigned, leases reclaimed and declined
// addresses reclaimed.
const (
	totalAddresses     = "total-addresses"
	assignedAddresses  = "assigned-addresses"
	cumulativeAssigned = "cumulative-assigned-addresses"
	reclaimedLeases    = "reclaimed-leases"
	reclaimedDeclined  = "reclaimed-declined-addresses"
)

// subnetKeyFormat is how Kea names a statistic of a subnet, subnet[N].<key>,
// and poolKeyFormat how it names, inside that key, a statistic of the pools
// of one pool-id, pool[P].<key>. Both write keys and read them back.
const (
	subnetKeyFormat = "subnet[%d].%s"
	poolKeyFormat   = "pool[%d].%s"
)

// subnetKey is Kea's name for the statistic key of the subnet with the
// given ID.
func subnetKey(id int, key string) string {
	return fmt.Sprintf(subnetKeyFormat, id, key)
}

// poolKey is Kea's name for the statistic key of the pools with the given
// pool-id in the subnet with the given ID.
func poolKey(subnetID, poolID int, key string) string {
	return subnetKey(subnetID, fmt.Sprintf(poolKeyFormat, poolID, key))
}

// readSubnetKey returns the subnet ID and the key of name, a statistic of a
// subnet as subnetKey writes it, and whether name is one.
func readSubnetKey(name string) (int, string, bool) {
	var id int
	var key string
	read, err := fmt.Sscanf(name, subnetKeyFormat, &id, &key)
	return id, key, read == 2 && err == nil
}

// readPoolKey returns the pool-id and the key of name, a subnet statistic's
// key as poolKey writes it inside subnetKey's, and whether name is one.
func readPoolKey(name string) (int, string, bool) {
	var poolID int
	var key string
	read, err := fmt.Sscanf(name, poolKeyFormat, &poolID, &key)
	return poolID, key, read == 2 && err == nil
}

// addSubnet adds subnet to Kea through client with subnet4-add.
func addSubnet(t *testing.T, client *kea.Client, subnet subnetDefinition) {
	t.Helper()
	callKea(t, client, "subnet4-add", map[string]any{"subnet4": []subnetDefinition{subnet}})
}

// callKea sends command with arguments, nil for none, through client and
// returns the reply's arguments; a failed call fails t.
func callKea(t *testing.T, client *kea.Client, command string, arguments any) json.RawMessage {
	t.Helper()
	reply, err := callKeaErr(t, client, command, arguments)
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	return reply
}

// callKeaErr sends command with arguments, nil for none, through client and
// returns the reply's arguments and the call's error; arguments that do not
// encode fail t.
func callKeaErr(t *testing.T, client *kea.Client, command string, arguments any) (json.RawMessage, error) {
	t.Helper()
	var encoded json.RawMessage
	if arguments != nil {
		var err error
		if encoded, err = json.Marshal(arguments); err != nil {
			t.Fatalf("encode the arguments of %s: %v", command, err)
		}
	}
	return client.Call(t.Context(), command, encoded)
}

// reconfigure sets Kea's configuration, read through client with
// config-get, again with config-set: a full reconfiguration that changes
// nothing in it.
func reconfigure(t *testing.T, client *kea.Client) {
	t.Helper()
	config := decodeInto[map[string]any](t, "config-get", callKea(t, client, "config-get", nil))
	callKea(t, client, "config-set", map[string]any{"Dhcp4": config["Dhcp4"]})
}

// sample is the newest value of one of Kea's statistics and when Kea set
// it.
type sample struct {
	value float64
	at    string
}

// statistics returns the newest sample of each of Kea's statistics whose
// newest sample is a number and a time, read through client with
// statistic-get-all. The values are decoded here rather than by the
// exporter's statistics mapping, so an exporter bug cannot look like Kea's.
// A statistic of any other shape is left out, not failed: the exporter
// tolerates one, and the check that every statistic is known reports a new
// one.
func statistics(t *testing.T, client *kea.Client) map[string]sample {
	t.Helper()
	reply := decodeInto[map[string][][]any](t, "statistic-get-all", callKea(t, client, "statistic-get-all", nil))
	samples := make(map[string]sample, len(reply))
	for name, history := range reply {
		if len(history) == 0 || len(history[0]) < 2 {
			continue
		}
		value, isNumber := history[0][0].(float64)
		at, isTime := history[0][1].(string)
		if isNumber && isTime {
			samples[name] = sample{value: value, at: at}
		}
	}
	return samples
}

// decodeInto decodes arguments, the arguments of command's reply, into a
// value of T; arguments that do not decode fail t.
func decodeInto[T any](t *testing.T, command string, arguments json.RawMessage) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(arguments, &value); err != nil {
		t.Fatalf("decode the reply to %s: %v", command, err)
	}
	return value
}
