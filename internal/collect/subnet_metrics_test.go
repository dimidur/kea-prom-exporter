package collect

import (
	"reflect"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// Tests for subnet_metrics.go: the subnet identity family, and a subnet as
// a series of it.

func TestASubnetsSeriesCarriesItsIdentityAndTheUserContextAskedFor(t *testing.T) {
	// The identity series joins any per-subnet series by subnet, and
	// carries the prefix, the shared network, empty outside one, and the
	// user-context values asked for, always 1; a label in the wrong place
	// would join a subnet to another's prefix.
	tests := []struct {
		name string
		id   uint32
		want map[string]string
	}{
		{"a subnet with user-context", 1, map[string]string{
			"subnet": "1", "prefix": "192.0.2.0/24", "shared_network": "", "context_comment": "", "context_site": "lab", "context_vlan": "30",
		}},
		{"a subnet without", 2, map[string]string{
			"subnet": "2", "prefix": "198.18.0.0/20", "shared_network": "", "context_comment": "", "context_site": "", "context_vlan": "",
		}},
		{"a subnet in a shared network", 3, map[string]string{
			"subnet": "3", "prefix": "203.0.113.0/26", "shared_network": "compat-net", "context_comment": "first in network",
			"context_site": "", "context_vlan": "",
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			config, err := decodeConfigSubnets(keatest.Arguments(t, keatest.ConfigGet321))
			if err != nil {
				t.Fatalf("decodeConfigSubnets: %v", err)
			}
			index := slices.IndexFunc(config.subnets, func(subnet subnetIdentity) bool { return subnet.id == testCase.id })
			if index < 0 {
				t.Fatalf("the capture configures no subnet %d", testCase.id)
			}
			subnet := config.subnets[index]
			labels, _ := newContextLabels([]string{"site", "vlan", "comment"})
			family := newSubnetInfo(labels)

			// Act
			series := promtest.Written(t, family.series(subnet))

			// Assert
			if got := promtest.Labels(series); !reflect.DeepEqual(got, testCase.want) || promtest.SampleValue(series) != 1 {
				t.Errorf("series %v = %v, want %v = 1", got, promtest.SampleValue(series), testCase.want)
			}
		})
	}
}
