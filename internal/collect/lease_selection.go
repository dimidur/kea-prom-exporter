package collect

// Which of the cached leases a scrape exports: every one, or those the HA
// list of the same scrape's status-get says this server serves.
//
// One reason to change: which leases count as this Kea's to export
// (docs/explanation/metrics.md, "Which peer exports leases").

import "slices"

// leaseSelection is which cached leases are exported, by the load-balancing
// peer Kea's HA hook places each with (cachedLease.peer). The zero value
// selects none.
type leaseSelection struct {
	// byPeer is whether the leases placed with each peer are selected, in
	// scopeOwningRoles' order.
	byPeer [len(scopeOwningRoles)]bool
	// unplaced is whether a lease placed with no peer is selected.
	unplaced bool
}

// exportSelection returns the selection of the cached leases export exports
// in a round whose replies said readings: every lease with the all export;
// with the active export those the HA list of the round's status-get says
// this server serves, none when that list was not read; none with the off
// export or one no export has.
func exportSelection(export LeaseExport, readings *roundReadings) leaseSelection {
	switch export {
	case leaseExportOff:
		return leaseSelection{}
	case leaseExportAll:
		return everyLease()
	case leaseExportActive:
		if !readings.haListRead {
			return leaseSelection{}
		}
		return servedByRelationships(readings.haList)
	default:
		return leaseSelection{}
	}
}

// everyLease returns the selection of every lease.
func everyLease() leaseSelection {
	selection := leaseSelection{unplaced: true}
	for peer := range selection.byPeer {
		selection.byPeer[peer] = true
	}
	return selection
}

// selects reports whether the selection selects lease.
func (s leaseSelection) selects(lease cachedLease) bool {
	if lease.peer == noLoadBalancingPeer {
		return s.unplaced
	}
	return s.byPeer[lease.peer]
}

// or returns the selection of every lease that s or other selects.
func (s leaseSelection) or(other leaseSelection) leaseSelection {
	for peer := range s.byPeer {
		s.byPeer[peer] = s.byPeer[peer] || other.byPeer[peer]
	}
	s.unplaced = s.unplaced || other.unplaced
	return s
}

// servedByRelationships returns the leases this server serves by
// relationships, the HA list of a status-get: every lease when it holds
// none, and otherwise each lease some relationship says this server serves.
func servedByRelationships(relationships []relationship) leaseSelection {
	if len(relationships) == 0 {
		return everyLease()
	}
	var selection leaseSelection
	for _, reported := range relationships {
		selection = selection.or(reported.leasesServed())
	}
	return selection
}

// leasesServed returns the leases r says this server serves, as Kea's HA
// hook decides it: outside load-balancing every lease, the primary's, while
// it serves the primary's scope; in load-balancing the leases placed with
// each peer whose scope it serves. A peer without a name owns no scope.
func (r relationship) leasesServed() leaseSelection {
	owners := r.scopeOwnerNames()
	served := func(owner string) bool {
		return owner != "" && slices.Contains(r.HAServers.Local.served, owner)
	}
	if r.HAMode != haModeLoadBalancing {
		if served(owners[primaryOwner]) {
			return everyLease()
		}
		return leaseSelection{}
	}
	var selection leaseSelection
	for peer, owner := range owners {
		selection.byPeer[peer] = served(owner)
	}
	return selection
}
