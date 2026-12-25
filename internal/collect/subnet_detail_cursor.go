package collect

// How far a read of every listed subnet's detail has got, and what it has
// found.
//
// One reason to change: how a read of subnet detail is resumed and what it
// keeps of each reply.

// subnetDetailCursor is how far a read of every listed subnet's detail has
// got: the hash of the configuration the read began on, the subnets
// subnet4-list listed then, and the identity found so far of those before
// the next. It sends no command itself. Make one with
// newSubnetDetailCursor.
type subnetDetailCursor struct {
	hash   string
	listed []subnetIdentity
	found  []subnetIdentity
	at     int
}

// newSubnetDetailCursor returns the subnetDetailCursor of a read of the
// detail of every subnet in listed, on the configuration whose hash is
// hash, with nothing read yet.
func newSubnetDetailCursor(hash string, listed []subnetIdentity) *subnetDetailCursor {
	return &subnetDetailCursor{hash: hash, listed: listed, found: make([]subnetIdentity, 0, len(listed))}
}

// next returns the ID of the listed subnet whose detail is read next, and
// true; false once every listed subnet's detail is read.
func (c *subnetDetailCursor) next() (uint32, bool) {
	if c.at == len(c.listed) {
		return 0, false
	}
	return c.listed[c.at].id, true
}

// advance moves the cursor past the subnet next returned, whose detail is
// detail: the subnet as listed, with the user-context detail carries, when
// Kea has it; left out when Kea says it no longer has it.
func (c *subnetDetailCursor) advance(detail subnetDetail) {
	subnet := c.listed[c.at]
	c.at++
	if !detail.found {
		return
	}
	subnet.context = detail.subnet.context
	c.found = append(c.found, subnet)
}

// result returns what the read has found: done, with every subnet found
// and the hash of the configuration it began on, once every listed
// subnet's detail is read; pending before.
func (c *subnetDetailCursor) result() subnetRead {
	if c.at < len(c.listed) {
		return subnetRead{state: subnetReadPending}
	}
	return subnetRead{state: subnetReadDone, subnets: c.found, hash: c.hash}
}
