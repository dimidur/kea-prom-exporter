package collect

// The shape of the HA hook's part of Kea's status-get reply, how it is
// decoded, and the nil-safe accessors over it.
//
// One reason to change: the HA hook's response shape.

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
)

// The paths of each half and of the states read from it, without the list's
// index: one path for the field, whichever relationship it is in; and the
// key within each half of its scopes.
const (
	localHalfPath     = haListField + ".ha-servers.local"
	localStateField   = localHalfPath + ".state"
	localScopesKey    = "scopes"
	partnerHalfPath   = haListField + ".ha-servers.remote"
	partnerStateField = partnerHalfPath + ".last-state"
	partnerScopesKey  = "last-scopes"
)

// haStateUnavailable is the HA state Kea records for a partner it failed to
// reach.
const haStateUnavailable = "unavailable"

// haModeLoadBalancing is the HA mode in which two peers share the leases.
const haModeLoadBalancing = "load-balancing"

// knownHAStates are the HA states Kea knows, in the order Kea lists them
// (ha_service_states.cc).
var knownHAStates = []string{
	"backup", "communication-recovery", "hot-standby", "load-balancing",
	"in-maintenance", "partner-down", "partner-in-maintenance",
	"passive-backup", "ready", "syncing", "terminated", "waiting",
	haStateUnavailable,
}

// localServer is the local half of a relationship. Kea sets server-name even
// in the modes where it omits the remote half. The scopes are decoded on
// their own, into served, so a list of the wrong type costs only its own
// series.
type localServer struct {
	Role       string          `json:"role"`
	State      string          `json:"state"`
	ServerName string          `json:"server-name"`
	Scopes     json.RawMessage `json:"scopes"`
	// served are the scopes Kea reports this server serving, read from
	// Scopes, and servedRead whether Kea reported a list that decoded.
	served     []string
	servedRead bool
}

// partnerServer is the remote half. A pointer, not a value: Kea omits it
// entirely in passive-backup mode and on a backup server, and a zero-valued
// struct is indistinguishable from a partner reporting empty strings and a
// false in-touch. The last scopes are decoded on their own, into
// lastServed, and the failure-detection counts and the clock skew stay raw,
// in RawFields: each is read on its own, so a value of the wrong type costs
// only its own series
// (docs/explanation/metrics.md, "Status fields the exporter cannot read"),
// and Kea writes the skew as null until it has measured it and again once
// the partner is unavailable.
type partnerServer struct {
	Age                      float64         `json:"age"`
	CommunicationInterrupted bool            `json:"communication-interrupted"`
	InTouch                  bool            `json:"in-touch"`
	LastState                string          `json:"last-state"`
	Role                     string          `json:"role"`
	ServerName               string          `json:"server-name"`
	LastScopes               json.RawMessage `json:"last-scopes"`
	// RawFields holds, raw and by name, every member no field above takes:
	// encoding/json/v2's embed option fills it.
	RawFields map[string]json.RawMessage `json:",embed"`
	// lastServed are the scopes Kea last recorded the partner serving, read
	// from LastScopes, and lastServedRead whether Kea reported a list that
	// decoded.
	lastServed     []string
	lastServedRead bool
}

// decodeRelationships decodes raw, status-get's HA list. A missing list is
// no relationship. It decodes as json.Unmarshal does, with v1's options, but
// by importing encoding/json/v2 directly: json.Unmarshal would honour
// partnerServer's embed option too, but would silently ignore it in a build
// with GOEXPERIMENT=nojsonv2, which this import makes fail instead. Each
// half's scope list is then read on its own, once, a list of the wrong type
// noted to unhandled under its path.
func decodeRelationships(raw json.RawMessage, unhandled noter) ([]relationship, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var relationships []relationship
	if err := jsonv2.Unmarshal(raw, &relationships, json.DefaultOptionsV1()); err != nil {
		return relationships, err
	}
	for i := range relationships {
		relationships[i].readScopes(unhandled)
	}
	return relationships, nil
}

// readScopes reads the scope list of each of r's halves, noting a list of
// the wrong type to unhandled under its path.
func (r *relationship) readScopes(unhandled noter) {
	local := &r.HAServers.Local
	local.served, local.servedRead = readField[[]string](local.Scopes, localScopesKey,
		pathNoter{field: localHalfPath, unhandled: unhandled})
	if partner := r.HAServers.Remote; partner != nil {
		partner.lastServed, partner.lastServedRead = readField[[]string](partner.LastScopes, partnerScopesKey,
			pathNoter{field: partnerHalfPath, unhandled: unhandled})
	}
}

// relationship is one entry of status-get's high-availability list: one
// relationship as this server sees it.
type relationship struct {
	HAMode    string `json:"ha-mode"`
	HAServers struct {
		Local  localServer    `json:"local"`
		Remote *partnerServer `json:"remote"`
	} `json:"ha-servers"`
}

// partnerRole is the partner's role, empty when Kea reports no remote half.
func (r relationship) partnerRole() string {
	if r.HAServers.Remote == nil {
		return ""
	}
	return r.HAServers.Remote.Role
}

// lastScopes returns the scopes Kea last recorded partner serving; read is
// false when Kea reported no list that decoded. A nil partner, the remote
// half Kea omits, has none.
func (partner *partnerServer) lastScopes() (scopes []string, read bool) {
	if partner == nil {
		return nil, false
	}
	return partner.lastServed, partner.lastServedRead
}

// recordIsCurrent reports whether what Kea recorded of partner still holds:
// Kea has a state for it, its last exchange with it did not fail, and
// communication with it is not interrupted. A nil partner, the remote half
// Kea omits, has no record.
func (partner *partnerServer) recordIsCurrent() bool {
	return partner != nil && partner.InTouch && partner.LastState != haStateUnavailable && !partner.CommunicationInterrupted
}
