package ha

// The shape of the HA hook's part of Kea's status-get reply.
//
// One reason to change: the HA hook's response shape, which Kea versions
// separately from the core statistics.

// localServer is the local half of a relationship. Kea sets server-name even
// in the modes where it omits the remote half, which is what makes it a
// usable fallback.
type localServer struct {
	Role       string `json:"role"`
	State      string `json:"state"`
	ServerName string `json:"server-name"`
}

// partnerServer is the remote half. A pointer, not a value: Kea omits it
// entirely in passive-backup mode and on a backup server, and a zero-valued
// struct is indistinguishable from a partner reporting empty strings and a
// false in-touch.
type partnerServer struct {
	Age                      float64 `json:"age"`
	CommunicationInterrupted bool    `json:"communication-interrupted"`
	InTouch                  bool    `json:"in-touch"`
	LastState                string  `json:"last-state"`
	Role                     string  `json:"role"`
	ServerName               string  `json:"server-name"`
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

// statusArguments is the part of status-get's arguments the HA metrics are
// read from; the full reply is much richer, and only the fields emit.go and
// identity.go read are decoded.
type statusArguments struct {
	HighAvailability []relationship `json:"high-availability"`
}
