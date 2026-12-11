package collect

// The shape of the HA hook's part of Kea's status-get reply, and the nil-safe
// accessors over it.
//
// One reason to change: the HA hook's response shape.

import "encoding/json"

// The paths of each half and of the fields read from it, without the list's
// index: one path for the field, whichever relationship it is in.
const (
	localHalfPath                  = haListField + ".ha-servers.local"
	localStateField                = localHalfPath + ".state"
	localScopesField               = localHalfPath + ".scopes"
	partnerHalfPath                = haListField + ".ha-servers.remote"
	partnerStateField              = partnerHalfPath + ".last-state"
	partnerScopesField             = partnerHalfPath + ".last-scopes"
	partnerClockSkewField          = partnerHalfPath + ".clock-skew"
	partnerUnackedClientsField     = partnerHalfPath + ".unacked-clients"
	partnerUnackedClientsLeftField = partnerHalfPath + ".unacked-clients-left"
	partnerConnectingClientsField  = partnerHalfPath + ".connecting-clients"
	partnerAnalyzedPacketsField    = partnerHalfPath + ".analyzed-packets"
)

// haStateUnavailable is the HA state Kea records for a partner it failed to
// reach.
const haStateUnavailable = "unavailable"

// knownHAStates are the HA states Kea knows, in the order Kea lists them
// (ha_service_states.cc).
var knownHAStates = []string{
	"backup", "communication-recovery", "hot-standby", "load-balancing",
	"in-maintenance", "partner-down", "partner-in-maintenance",
	"passive-backup", "ready", "syncing", "terminated", "waiting",
	haStateUnavailable,
}

// localServer is the local half of a relationship. Kea sets server-name even
// in the modes where it omits the remote half. The scopes stay raw, to be
// read on their own, so a list of the wrong type costs only its own series.
type localServer struct {
	Role       string          `json:"role"`
	State      string          `json:"state"`
	ServerName string          `json:"server-name"`
	Scopes     json.RawMessage `json:"scopes"`
}

// partnerServer is the remote half. A pointer, not a value: Kea omits it
// entirely in passive-backup mode and on a backup server, and a zero-valued
// struct is indistinguishable from a partner reporting empty strings and a
// false in-touch. The failure-detection counts, the clock skew and the last
// scopes stay raw, to be read one by one, so a value of the wrong type costs
// only its own series (docs/explanation/metrics.md, "Status fields the
// exporter cannot read"), and Kea writes the skew as null until it has
// measured it and again once the partner is unavailable.
type partnerServer struct {
	Age                      float64         `json:"age"`
	CommunicationInterrupted bool            `json:"communication-interrupted"`
	InTouch                  bool            `json:"in-touch"`
	LastState                string          `json:"last-state"`
	Role                     string          `json:"role"`
	ServerName               string          `json:"server-name"`
	ClockSkew                json.RawMessage `json:"clock-skew"`
	UnackedClients           json.RawMessage `json:"unacked-clients"`
	UnackedClientsLeft       json.RawMessage `json:"unacked-clients-left"`
	ConnectingClients        json.RawMessage `json:"connecting-clients"`
	AnalyzedPackets          json.RawMessage `json:"analyzed-packets"`
	LastScopes               json.RawMessage `json:"last-scopes"`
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

// lastScopes reads the scopes Kea last recorded partner serving, noting a
// list of the wrong type to unhandled; read is false when there is none to
// read. A nil partner, the remote half Kea omits, has none.
func (partner *partnerServer) lastScopes(unhandled noter) (scopes []string, read bool) {
	if partner == nil {
		return nil, false
	}
	return readField[[]string](partner.LastScopes, partnerScopesField, unhandled)
}
