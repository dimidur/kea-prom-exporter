package collect

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	"github.com/prometheus/client_golang/prometheus"
)

// Tests for subnet_cache.go: the cached subnet identity, and how it is
// emitted.

// subnetTime is the time a test's subnet identity is read at, a whole
// second.
var subnetTime = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

// subnetCacheCollector is a prometheus.Collector of a subnetCache whose
// identity is of family: it describes the subnet families and emits the
// cache.
type subnetCacheCollector struct {
	cache  *subnetCache
	family subnetInfo
}

// Describe sends the subnet families.
func (c subnetCacheCollector) Describe(out chan<- *prometheus.Desc) {
	out <- c.family.desc
	out <- subnetInfoReadTime
}

// Collect emits the cache.
func (c subnetCacheCollector) Collect(out chan<- prometheus.Metric) { c.cache.emit(out) }

// configuredSnapshot returns the snapshot of the subnets the config-get
// capture configures, as series of family, read at subnetTime.
func configuredSnapshot(t *testing.T, family subnetInfo) subnetSnapshot {
	t.Helper()
	config, err := decodeConfigSubnets(keatest.Arguments(t, keatest.ConfigGet321))
	if err != nil {
		t.Fatalf("decodeConfigSubnets: %v", err)
	}
	return newSubnetSnapshot(family, config.subnets, config.hash, subnetTime)
}

func TestACacheEmitsNothingBeforeItIsStored(t *testing.T) {
	// Before identity was first read there is nothing to say about the
	// subnets, not even when they were read; a read time of zero would
	// read as a cache stale since 1970.

	// Arrange
	var cache subnetCache
	family := newSubnetInfo(nil)

	// Act
	emitted := promtest.CollectAll(subnetCacheCollector{&cache, family})

	// Assert
	if _, cached := cache.load(); len(emitted) != 0 || cached {
		t.Errorf("an empty cache emitted %d series and reads as cached %v, want none and false", len(emitted), cached)
	}
}

func TestACacheEmitsEachCachedSubnetAndWhenItWasRead(t *testing.T) {
	// Every subnet read is exported, once, and the read time lets an alert
	// see a cache gone stale, which kea_up deliberately does not show.

	// Arrange
	labels, _ := newContextLabels([]string{"site"})
	family := newSubnetInfo(labels)
	var cache subnetCache
	cache.store(configuredSnapshot(t, family))

	// Act
	families := promtest.Gather(t, subnetCacheCollector{&cache, family})

	// Assert
	ids := slices.Sorted(slices.Values(promtest.LabelValues(families, "kea_dhcp4_subnet_info", "subnet")))
	if want := []string{"1", "2", "3", "4"}; !slices.Equal(ids, want) {
		t.Errorf("exported subnets %v, want %v", ids, want)
	}
	if readAt, want := promtest.SumOf(families, "kea_exporter_subnet_info_read_time_seconds"), float64(subnetTime.Unix()); readAt != want {
		t.Errorf("read time %v, want %v", readAt, want)
	}
}

func TestConfirmingACachedIdentityMovesOnlyWhenItWasRead(t *testing.T) {
	// A hash found unchanged says the cached identity is still Kea's, so
	// the read time moves on while the identity and its hash stay as read;
	// otherwise an unchanged configuration would read as a stale cache.

	// Arrange
	snapshot := configuredSnapshot(t, newSubnetInfo(nil))
	var cache subnetCache
	cache.store(snapshot)
	later := subnetTime.Add(5 * time.Minute)

	// Act
	cache.confirm(later)

	// Assert
	confirmed, _ := cache.load()
	if !confirmed.readAt.Equal(later) || confirmed.hash != snapshot.hash || !reflect.DeepEqual(confirmed.info, snapshot.info) {
		t.Errorf("confirmed at %v with hash %q and %d series, want at %v with %q and the same %d",
			confirmed.readAt, confirmed.hash, len(confirmed.info), later, snapshot.hash, len(snapshot.info))
	}
}

func TestConfirmingBeforeAnyReadCachesNothing(t *testing.T) {
	// Nothing read cannot be found unchanged; the cache stays empty, so the
	// round still sees that nothing was ever read.

	// Arrange
	var cache subnetCache

	// Act
	cache.confirm(subnetTime)

	// Assert
	if _, cached := cache.load(); cached {
		t.Error("a cache confirmed before any store reads as cached, want not")
	}
}
