package ha

// The labels that identify a relationship's series.
//
// One reason to change: how a relationship's labels are derived
// (docs/explanation/metrics.md, "HA relationship labels").

import "strconv"

// identity is the pair of label values that identifies one relationship's
// series.
type identity struct{ relationship, peer string }

// identity derives the two labels every relationship-scoped HA metric
// carries: relationship, the lower of the two server names, and peer, the
// partner's. Kea's uniqueness rule is what makes min() a stable, unique key
// that both nodes of a pair agree on.
//
// With no remote half there is no pair to choose from and both fall back to
// the local name; identities keeps those distinct.
func (r relationship) identity() identity {
	localName := r.HAServers.Local.ServerName
	partner := r.HAServers.Remote
	if partner == nil || partner.ServerName == "" {
		return identity{relationship: localName, peer: localName}
	}
	if localName == "" {
		return identity{relationship: partner.ServerName, peer: partner.ServerName}
	}
	return identity{relationship: min(localName, partner.ServerName), peer: partner.ServerName}
}

// identities derives the label pair for every relationship and guarantees
// the pairs are distinct, against input that did not come from a healthy Kea
// (docs/explanation/metrics.md, "Defensive choices").
func identities(relationships []relationship) []identity {
	out := make([]identity, len(relationships))
	seen := make(map[identity]bool, len(relationships))
	for i, entry := range relationships {
		id := entry.identity()
		derived := id.relationship
		// Suffixing the relationship separates the label sets; the loop
		// covers a suffix that collides in turn.
		for suffix := i; seen[id]; suffix++ {
			id.relationship = derived + "#" + strconv.Itoa(suffix)
		}
		seen[id] = true
		out[i] = id
	}
	return out
}
