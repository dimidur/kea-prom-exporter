package collect

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
)

// Tests for scrapers.go that need what only this package reaches: the round
// as a prometheus.Collector, what the scrapers describe against what they
// yield, and the package's slow Kea, the order of the scrapers against a
// subnet read that takes most of a round. The timing tests run in a synctest
// bubble, whose clock moves only when every goroutine in it is blocked.

func TestEveryFamilyIsDescribedOnceAndAHealthyKeaYieldsEach(t *testing.T) {
	// A family left out of Describe is emitted but never described, which the
	// pedantic registry promtest.Gather uses rejects. This pins the rest:
	// each family is described once, and a healthy Kea yields every family
	// described, so no description outlives the family it was for, with the
	// lease, subnet and per-pool exports off and on.
	tests := []struct {
		name    string
		options Options
	}{
		{"the lease export off", Options{}},
		{"the per-pool export", Options{Statistics: StatisticsOptions{ExportPools: true}}},
		{"the all lease export", leaseOptions(leaseInterval)},
		{"the active lease export", activeOptions(leaseInterval)},
		{"the subnet export", subnetOptions()},
		{"the subnet export with user-context", subnetOptions("site", "vlan")},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t, leaseAddresses...)
			collector := NewRoundRunner(kea, testCase.options, logtest.QuietLogger, clocktest.Stopped).collectorFor(t.Context())

			// Act
			described := promtest.DescribedNames(t, collector)
			families := promtest.Gather(t, collector)

			// Assert
			counts := map[string]int{}
			for _, name := range described {
				counts[name]++
			}
			for name, count := range counts {
				if count != 1 {
					t.Errorf("%s is described %d times, want once", name, count)
				}
			}
			var yielded []string
			for _, family := range families {
				yielded = append(yielded, family.GetName())
			}
			if want := slices.Sorted(maps.Keys(counts)); !slices.Equal(slices.Sorted(slices.Values(yielded)), want) {
				t.Errorf("a healthy Kea yields %v, want every family described: %v", slices.Sorted(slices.Values(yielded)), want)
			}
		})
	}
}

func TestALeaseExportNoExportHasStopsTheExporterAtStart(t *testing.T) {
	// Only a value no name sets can reach the factory without an export of
	// its own; building the scrapers then panics, so the exporter stops at
	// start rather than run without the export asked for.

	// Arrange
	options := Options{Leases: LeaseOptions{Export: LeaseExport(len(LeaseExportNames()))}}

	// Act
	recovered := panicOf(func() { newScrapers(options, clocktest.Stopped, logtest.QuietLogger) })

	// Assert
	if err, _ := recovered.(error); !errors.Is(err, errNoSuchLeaseExport) {
		t.Errorf("newScrapers panicked with %v, want errNoSuchLeaseExport", recovered)
	}
}

func TestTheActiveExportSendsStatusGetBeforeASubnetReadThatTakesMostOfTheRound(t *testing.T) {
	// status-get carries Kea's health and HA state, and its HA list picks
	// the leases the active export exports, so it is sent before the subnet
	// commands and a long subnet read cannot take its time: it succeeds, and
	// the leases exported are those its HA list says this server serves, a
	// standby's none. A round given 1100 ms runs 1000 ms, answerMargin short
	// of it; status-get takes 50 ms, each subnet4-get 150 ms and each lease
	// page 10 ms: status-get from 0 to 50 ms, then the subnet4-get calls and
	// the lease pages in turns, the four calls and the three pages taking
	// 630 ms together and ending by 680 ms.
	tests := []struct {
		name   string
		status string
		want   []string
	}{
		{"a primary, which serves every lease", keatest.StatusGet, leaseAddresses},
		{"a standby, which serves none", keatest.StatusGetStandby, nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				kea := newSubnetKea(t, leaseAddresses...)
				kea.Replies[cmdStatusGet] = keatest.Arguments(t, testCase.status)
				kea.OnCall = takingTime(map[string]time.Duration{
					cmdStatusGet:     50 * time.Millisecond,
					cmdSubnet4Get:    150 * time.Millisecond,
					cmdLease4GetPage: 10 * time.Millisecond,
				})
				runner := NewRoundRunner(kea, subnetAndLeaseOptions(leaseExportActive), logtest.QuietLogger, clocktest.At(subnetTime).Now)
				ctx := deadlineAfter(t, 1100*time.Millisecond)

				// Act
				families := gather(t, ctx, runner)

				// Assert
				sent := kea.Commands()
				if want := []string{"statistic-get-all", cmdStatusGet}; !slices.Equal(sent[:min(2, len(sent))], want) {
					t.Errorf("the round sent %q, want %q before any subnet command or lease page", sent, want)
				}
				if details, pages := commandCount(kea, cmdSubnet4Get), commandCount(kea, cmdLease4GetPage); details != 4 || pages != 3 {
					t.Errorf("the round sent %d subnet4-get and %d lease pages, want 4 and 3", details, pages)
				}
				if up, statusUp := promtest.SumOf(families, "kea_up"), promtest.ValuesByLabel(families, "kea_command_up", "command")[cmdStatusGet]; up != 1 || statusUp != 1 {
					t.Errorf("kea_up %v, kea_command_up of status-get %v; want 1 and 1", up, statusUp)
				}
				if relationships := promtest.FamilySize(families, "kea_dhcp4_ha_relationship_info"); relationships == 0 {
					t.Error("the round exported no kea_dhcp4_ha_relationship_info, want the HA list's relationships")
				}
				if exported := promtest.FamilySize(families, "kea_dhcp4_subnet_info"); exported != 4 {
					t.Errorf("the round exported %d subnets, want the 4 captured", exported)
				}
				if ips := exportedIPs(t, families); !slices.Equal(ips, testCase.want) {
					t.Errorf("the round exported the leases %v, want %v", ips, testCase.want)
				}
			})
		})
	}
}
