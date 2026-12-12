package collect

// Which scopes a relationship's scope series cover.
//
// One reason to change: which names count as a scope a peer could serve
// (docs/explanation/metrics.md, "Scopes served").

import "slices"

// scopeOwningRoles are the roles whose server owns a scope of its own name:
// Kea gives a primary and a secondary one each, and a standby or a backup
// none.
var scopeOwningRoles = []string{"primary", "secondary"}

// ownsScope reports whether a server of role owns a scope of its own name.
func ownsScope(role string) bool {
	return slices.Contains(scopeOwningRoles, role)
}

// scopeCandidates returns the scopes a peer of r could serve: the name of
// each of r's servers that owns a scope, and every name in localScopes and
// partnerScopes, the scope lists Kea reports for r's two halves. Each
// non-empty name is listed once, sorted.
func (r relationship) scopeCandidates(localScopes, partnerScopes []string) []string {
	candidates := slices.Concat(r.scopeOwners(), localScopes, partnerScopes)
	candidates = slices.DeleteFunc(candidates, func(name string) bool { return name == "" })
	slices.Sort(candidates)
	return slices.Compact(candidates)
}

// scopeOwners returns the names of r's servers that own a scope.
func (r relationship) scopeOwners() []string {
	var owners []string
	if local := r.HAServers.Local; ownsScope(local.Role) {
		owners = append(owners, local.ServerName)
	}
	if partner := r.HAServers.Remote; partner != nil && ownsScope(partner.Role) {
		owners = append(owners, partner.ServerName)
	}
	return owners
}
