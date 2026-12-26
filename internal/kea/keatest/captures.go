// Package keatest is test support for code that talks to Kea: what Kea
// says, and stand-ins that answer in its place. The fake Kea a scrape calls
// is collecttest.Kea.
package keatest

// Replies captured from a live Kea 3.2.0 control socket, with hostnames
// replaced by neutral peer names, and from the Kea the compatibility check
// runs: a status-get from 3.2.1, which has no HA hook, lease4-get-page
// replies from 3.2.1, holding only the leases the check seeds, 3.2.1's
// replies about the check's subnets and configuration, and its
// statistic-get-all after allocation failures and around subnet commands on
// pools with and without a pool-id. Testing against
// captured output rather than hand-written JSON is the point: it pins the
// exporter to the shape Kea actually emits, including the per-pool statistic
// dimension that only appears on 3.x.
//
// One reason to change: a capture is added or retaken.

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

// The captures, by file name under testdata/.
const (
	StatisticGetAll        = "statistic-get-all.json"
	StatisticGetAllStandby = "statistic-get-all-standby.json"
	// Kea 3.2.1's statistic-get-all from the compatibility check's Kea of
	// TestARealKeaCountsAllocationFailuresAsAPerSubnetExportNeeds, after its
	// failures: subnet 1's by subnet and attempts exhausted, the pool-less
	// subnet 5's by subnet and no pools, a shared network's in each of its
	// subnets 3 and 4, and one dropped packet.
	StatisticGetAllWithFailures321 = "statistic-get-all-with-failures-3.2.1.json"
	// Kea 3.2.1's statistic-get-all from the compatibility check's Kea of
	// TestARealKeaCountsPerPoolStatisticsAsAPerPoolExportNeeds, after a full
	// reconfiguration: every subnet's pool capacities add up to its own;
	// subnet 1's pools are under pool-id 0, subnet 2's under pool-ids 9 and
	// 7, and subnet 2 has a pool-id 0 with assigned addresses and no
	// capacity.
	StatisticGetAllPoolsReconfigured321 = "statistic-get-all-pools-reconfigured-3.2.1.json"
	// The same Kea's statistic-get-all right after a subnet4-add: subnets 1
	// and 2 count their pools' capacities twice, the added subnet 3 once,
	// and subnet 2 has a pool-id 0 with assigned addresses and no capacity.
	StatisticGetAllPoolsAfterSubnet4Add321 = "statistic-get-all-pools-after-subnet4-add-3.2.1.json"
	StatusGet                              = "status-get.json"
	StatusGetNoHA                          = "status-get-no-ha.json"
	StatusGetPartnerDown                   = "status-get-partner-down.json"
	StatusGetStandby                       = "status-get-standby.json"
	// Kea 3.2.1's replies to lease4-get-page over the compatibility check's
	// leases, three a page: the first page, which is full; the last, which
	// is short; and the empty page after it.
	Lease4GetPage321      = "lease4-get-page-3.2.1.json"
	Lease4GetPageLast321  = "lease4-get-page-last-3.2.1.json"
	Lease4GetPageEmpty321 = "lease4-get-page-empty-3.2.1.json"
	// Kea 3.2.1's replies about the compatibility check's subnets: two of
	// their own, the first with a user context, and two in a shared
	// network. From the Kea with the subnet_cmds hook: list-commands;
	// subnet4-list; subnet4-get of the subnet with a user context, the one
	// without, one in the shared network, and an ID no subnet has. From the
	// same Kea without the hook: list-commands, the refused subnet4-list,
	// and config-hash-get and config-get, which carry the same hash.
	ListCommands321             = "list-commands-3.2.1.json"
	ListCommandsNoSubnetCmds321 = "list-commands-no-subnet-cmds-3.2.1.json"
	Subnet4List321              = "subnet4-list-3.2.1.json"
	Subnet4Get321               = "subnet4-get-3.2.1.json"
	Subnet4GetNoContext321      = "subnet4-get-no-context-3.2.1.json"
	Subnet4GetInNetwork321      = "subnet4-get-in-network-3.2.1.json"
	Subnet4GetMissing321        = "subnet4-get-missing-3.2.1.json"
	Subnet4ListUnsupported321   = "subnet4-list-unsupported-3.2.1.json"
	ConfigHashGet321            = "config-hash-get-3.2.1.json"
	ConfigGet321                = "config-get-3.2.1.json"
)

// HealthyCaptures maps each command a scrape sends to the capture of the
// healthy Kea's reply to it.
func HealthyCaptures() map[string]string {
	return map[string]string{
		"statistic-get-all": StatisticGetAll,
		"status-get":        StatusGet,
	}
}

//go:embed testdata/*.json
var captures embed.FS

// Reply is the capture called name as Kea sent it: the whole reply, envelope
// included.
func Reply(t testing.TB, name string) []byte {
	t.Helper()
	reply, err := captures.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read capture %s: %v", name, err)
		return nil
	}
	return reply
}

// Arguments is the arguments of the first reply in the capture called name:
// what a Kea client returns for it.
func Arguments(t testing.TB, name string) json.RawMessage {
	t.Helper()
	arguments, err := firstArguments(Reply(t, name))
	if err != nil {
		t.Fatalf("capture %s: %v", name, err)
		return nil
	}
	return arguments
}

// firstArguments is the arguments of the first reply in Kea's reply array.
func firstArguments(reply []byte) (json.RawMessage, error) {
	var replies []struct {
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(reply, &replies); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	if len(replies) == 0 {
		return nil, errors.New("holds no reply")
	}
	return replies[0].Arguments, nil
}

// Statistics decodes a statistic-get-all capture to its statistics, keyed by
// name, each decoded as Statistic: json.RawMessage for Kea's raw sample
// encoding, [][]json.RawMessage for its samples, newest first, each a value
// and a timestamp.
func Statistics[Statistic any](t testing.TB, name string) map[string]Statistic {
	t.Helper()
	var statistics map[string]Statistic
	if err := json.Unmarshal(Arguments(t, name), &statistics); err != nil {
		t.Fatalf("decode the statistics of %s: %v", name, err)
		return nil
	}
	return statistics
}
