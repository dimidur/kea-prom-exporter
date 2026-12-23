package collect

// Which scopes a relationship's servers own, and which a peer could serve.
//
// One reason to change: which names count as a scope a peer could serve, and
// whose scope each is (docs/explanation/metrics.md, "Scopes served").

import "slices"

// scopeOwningRoles are the roles whose server owns a scope of its own name,
// in Kea's order of peers, the primary first: Kea gives a primary and a
// secondary one each, and a standby or a backup none.
var scopeOwningRoles = [...]string{"primary", "secondary"}

// primaryOwner is the index of the primary in scopeOwningRoles.
const primaryOwner = 0

// scopeCandidates returns the scopes a peer of r could serve: the name of
// each of r's servers that owns a scope, and every name in localScopes and
// partnerScopes, the scope lists Kea reports for r's two halves. Each
// non-empty name is listed once, sorted.
func (r relationship) scopeCandidates(localScopes, partnerScopes []string) []string {
	owners := r.scopeOwnerNames()
	candidates := slices.Concat(owners[:], localScopes, partnerScopes)
	candidates = slices.DeleteFunc(candidates, func(name string) bool { return name == "" })
	slices.Sort(candidates)
	return slices.Compact(candidates)
}

// scopeOwnerNames returns, for each role of scopeOwningRoles in its order,
// the name of r's server in that role; empty for a role no server of r has.
func (r relationship) scopeOwnerNames() [len(scopeOwningRoles)]string {
	var names [len(scopeOwningRoles)]string
	nameOwner := func(role, serverName string) {
		if owner := slices.Index(scopeOwningRoles[:], role); owner >= 0 {
			names[owner] = serverName
		}
	}
	nameOwner(r.HAServers.Local.Role, r.HAServers.Local.ServerName)
	if partner := r.HAServers.Remote; partner != nil {
		nameOwner(partner.Role, partner.ServerName)
	}
	return names
}
