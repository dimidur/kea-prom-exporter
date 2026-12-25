package collect

// The reader of Kea's subnet identity: what one read finds, whichever way it
// reads.
//
// One reason to change: what a read of subnet identity provides.

import "context"

// subnetReadState is how far one read of subnet identity got.
type subnetReadState int

const (
	// subnetReadDone read every subnet's identity.
	subnetReadDone subnetReadState = iota + 1
	// subnetReadUnchanged found the configuration's hash equal to the one
	// the cached identity was read from, and read nothing more.
	subnetReadUnchanged
	// subnetReadPending read part of the identity, and goes on from there
	// the next time.
	subnetReadPending
)

// subnetRead is what one read of subnet identity found: how far it got and,
// once done, every subnet's identity and the hash of the configuration it
// was read from, empty for a way that reads none.
type subnetRead struct {
	state   subnetReadState
	subnets []subnetIdentity
	hash    string
}

// subnetReader reads Kea's subnet identity one way.
type subnetReader interface {
	// read sends the commands of a read through recorder and returns what
	// the read found, cachedHash being the hash of the configuration the
	// cached identity was read from, empty when none is cached or it was
	// read without one. A read that can go on later starts a call it could
	// leave for later only while one fits before ctx's deadline, as
	// nextCallFits judges it. A command that fails ends the read with its
	// error, which recorder has recorded.
	read(ctx context.Context, recorder *outcomeRecorder, cachedHash string) (subnetRead, error)
	// commands are every command a read may send, each once.
	commands() []string
}
