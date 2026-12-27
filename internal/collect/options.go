package collect

// The options a round runner takes: which optional exports a round runs,
// and how its exports differ from their defaults.
//
// One reason to change: an optional export or a setting of an export is
// added, or what sets it.

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// Options are how a round exports: its optional exports, each off in the
// zero value, and how its other exports differ from their defaults, each
// at its default in the zero value.
type Options struct {
	// Leases is how Kea's leases are exported.
	Leases LeaseOptions
	// Subnets is how Kea's subnet identity is exported.
	Subnets SubnetOptions
	// Statistics is how Kea's statistics are exported.
	Statistics StatisticsOptions
}

// StatisticsOptions are how Kea's statistics are exported.
type StatisticsOptions struct {
	// OmitAllocationFailureZeros leaves out each scope and cause of a
	// configured subnet's allocation failures until Kea counts a failure
	// under it; by default each is exported at 0 until then.
	OmitAllocationFailureZeros bool
	// ExportPools is whether the statistics of each subnet's pools are
	// exported, by pool-id; by default they are not.
	ExportPools bool
}

// SubnetOptions are how Kea's subnet identity is exported.
type SubnetOptions struct {
	// Export is whether subnet identity is exported.
	Export bool
	// RefreshInterval is how long after a refresh of subnet identity the
	// next is due; 0 or less refreshes it every scrape.
	RefreshInterval time.Duration
	// ContextKeys are the keys of each subnet's user-context exported as
	// labels; none exports no user-context.
	ContextKeys []string
}

// LeaseOptions are how Kea's leases are exported.
type LeaseOptions struct {
	// Export is which leases are exported.
	Export LeaseExport
	// RefreshInterval is how long one read of Kea's whole lease table is
	// spread over; 0 or less reads it without pacing.
	RefreshInterval time.Duration
	// PageSize is the number of leases each lease4-get-page asks for; at
	// least 1.
	PageSize uint32
}

// MinLeasePageSize is the smallest page the cost of merging justifies:
// merging a page copies the cached leases, so one read of n leases in pages
// of p copies about n*n/p of them.
const MinLeasePageSize = 1000

// LeaseExport is which of Kea's leases are exported, set by its name. Its
// zero value exports none and sends no lease command.
type LeaseExport int

// The lease exports.
const (
	leaseExportOff LeaseExport = iota
	// leaseExportActive exports each lease in use that this server serves,
	// as Kea's HA hook decides it; every one without the hook, and none in
	// a scrape whose status-get fails or whose HA list cannot be read.
	leaseExportActive
	// leaseExportAll exports every lease in use.
	leaseExportAll
)

// leaseExportNames are the names of the lease exports, by value.
var leaseExportNames = [...]string{leaseExportOff: "off", leaseExportActive: "active", leaseExportAll: "all"}

// LeaseExportNames returns the names of the lease exports, the one of the
// zero value first.
func LeaseExportNames() []string { return slices.Clone(leaseExportNames[:]) }

// Why a lease export cannot be set or printed.
var (
	// errUnknownLeaseExport refuses a name no export has, without quoting
	// the name.
	errUnknownLeaseExport = errors.New("not a lease export; the exports are " + strings.Join(leaseExportNames[:], ", "))
	// errNoSuchLeaseExport refuses to print a value no export has.
	errNoSuchLeaseExport = errors.New("no lease export has this value")
)

// MarshalText returns the export's name, and refuses a value no export has
// with errNoSuchLeaseExport.
func (e LeaseExport) MarshalText() ([]byte, error) {
	if e < 0 || int(e) >= len(leaseExportNames) {
		return nil, errNoSuchLeaseExport
	}
	return []byte(leaseExportNames[e]), nil
}

// UnmarshalText sets the export to the one called text, and refuses a name
// none has with errUnknownLeaseExport, leaving the export as it was.
func (e *LeaseExport) UnmarshalText(text []byte) error {
	index := slices.Index(leaseExportNames[:], string(text))
	if index < 0 {
		return errUnknownLeaseExport
	}
	*e = LeaseExport(index)
	return nil
}
