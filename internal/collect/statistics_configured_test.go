package collect

import (
	"encoding/json"
	"maps"
	"testing"
)

// Tests for statistics_configured.go: recognising a subnet Kea no longer
// configures.

func TestOnlyTheAssignedGaugeIsCheckedForARemovedSubnet(t *testing.T) {
	// An unmapped statistic, or one not exported, carries no labels, so the
	// removed-subnet check must not read one, and a subnet's other series
	// stay as Kea reports them whether or not it is configured.
	for name, classified := range map[string]statisticClassification{
		"unmapped":       classifyStatistic("some-future-statistic"),
		"not exported":   classifyStatistic("subnet[1].pool[0].assigned-addresses"),
		"another gauge":  classifyStatistic("subnet[1].declined-addresses"),
		"another metric": classifyStatistic("pkt4-discover-received"),
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange: no subnet is configured.
			configured := map[string]struct{}{}

			// Act
			removed := isRemovedSubnetGauge(classified, configured)

			// Assert
			if removed {
				t.Error("isRemovedSubnetGauge = true for a statistic other than the assigned gauge, want false")
			}
		})
	}
}

func TestConfiguredSubnetsAreThoseWithACapacity(t *testing.T) {
	// Kea reports total-addresses only for configured subnets, so that key
	// alone marks a subnet as configured: per-pool and server-wide capacities
	// do not, and a malformed key is no subnet at all. An empty ID is the
	// empty label the classifier gives every key of that subnet.

	// Arrange
	stats := map[string]json.RawMessage{
		"subnet[1].total-addresses":         nil,
		"subnet[1].assigned-addresses":      nil,
		"subnet[7].assigned-addresses":      nil,
		"subnet[12].total-addresses":        nil,
		"subnet[9].pool[0].total-addresses": nil,
		"subnet[5]_total-addresses":         nil,
		"subnet[].total-addresses":          nil,
		"total-addresses":                   nil,
	}

	// Act
	configured := configuredSubnets(stats)

	// Assert
	want := map[string]struct{}{"1": {}, "12": {}, "": {}}
	if !maps.Equal(configured, want) {
		t.Errorf("configuredSubnets = %v, want %v", configured, want)
	}
}
