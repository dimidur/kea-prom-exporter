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
// was read from, empty for a way that reads none. A pending read that goes
// on with calls of its way holds them in calls, nil otherwise.
type subnetRead struct {
	state   subnetReadState
	subnets []subnetIdentity
	hash    string
	calls   subnetCalls
}

// subnetCalls are the calls a pending read of subnet identity has left,
// which its way sends one at a time.
type subnetCalls interface {
	// sendNext sends the next call through recorder under ctx and returns
	// the read as it then stands: pending with its calls while another is
	// left, done once none is. A call that fails stops the calls there: it
	// returns no read, and so no calls, with its error, which recorder has
	// recorded, and the read goes on from that call the next time.
	sendNext(ctx context.Context, recorder *outcomeRecorder) (subnetRead, error)
}

// subnetReader reads Kea's subnet identity one way.
type subnetReader interface {
	// read sends the commands of a read that cannot be left for later
	// through recorder and returns what the read found, cachedHash being the
	// hash of the configuration the cached identity was read from, empty
	// when none is cached or it was read without one. A read that goes on
	// with calls of its way returns pending, with those calls, which it
	// sends none of itself. A command that fails ends the read: it returns
	// no read, and so no calls, with its error, which recorder has recorded.
	read(ctx context.Context, recorder *outcomeRecorder, cachedHash string) (subnetRead, error)
	// commands are every command a read may send, each once, its calls
	// included.
	commands() []string
}
