package collect

// Reading subnet identity with user-context: subnet4-list, then subnet4-get
// for each subnet, over as many reads as the time each read has needs.
//
// One reason to change: how subnet identity with user-context is read and
// resumed.

import (
	"context"
	"encoding/json"
	"time"
)

// subnetDetailProgress is how far a read of every subnet's detail has got:
// the hash of the configuration the read began on, the subnets subnet4-list
// listed then, and the identity read so far of those before next.
type subnetDetailProgress struct {
	hash   string
	listed []subnetIdentity
	read   []subnetIdentity
	next   int
}

// subnetDetailReader reads subnet identity with user-context: once
// config-hash-get says the configuration is not the one the cached identity
// was read from, subnet4-list, then subnet4-get for each subnet listed,
// while one fits before ctx's deadline, as nextCallFits judges it. A read
// cut short there, or stopped by a failed command, goes on from the subnet
// it stopped at the next time, on the configuration it began on; a later
// hash shows any change since. Only one read may run at a time. The zero
// value has no read under way.
type subnetDetailReader struct {
	// progress is nil while no read is under way.
	progress *subnetDetailProgress
}

// subnetDetailQuery is the arguments subnet4-get takes to return one subnet.
type subnetDetailQuery struct {
	ID uint32 `json:"id"`
}

// read goes on with the read under way, or begins one as the reader
// describes, and returns what it found, as subnetReader describes. A
// subnet subnet4-get says Kea no longer has is left out.
func (r *subnetDetailReader) read(ctx context.Context, recorder *outcomeRecorder, cachedHash string) (subnetRead, error) {
	if r.progress == nil {
		begun, unchanged, err := r.begin(ctx, recorder, cachedHash)
		if err != nil || unchanged {
			return begun, err
		}
	}
	progress := r.progress
	var lastTook time.Duration
	for progress.next < len(progress.listed) {
		if !nextCallFits(ctx, lastTook) {
			return subnetRead{state: subnetReadPending}, nil
		}
		subnet := progress.listed[progress.next]
		detail, took, err := timedCall(func() (subnetDetail, error) {
			return getSubnetDetail(ctx, recorder, subnet.id)
		})
		lastTook = took
		if err != nil {
			return subnetRead{}, err
		}
		if detail.found {
			subnet.context = detail.subnet.context
			progress.read = append(progress.read, subnet)
		}
		progress.next++
	}
	r.discard()
	return subnetRead{state: subnetReadDone, subnets: progress.read, hash: progress.hash}, nil
}

// begin sends config-hash-get through recorder and, when the hash is not
// cachedHash, subnet4-list, and puts a read of the subnets listed under
// way; it returns true, with the read that found the hash unchanged, when
// it is cachedHash.
func (r *subnetDetailReader) begin(ctx context.Context, recorder *outcomeRecorder, cachedHash string) (subnetRead, bool, error) {
	hash, unchanged, err := readConfigHash(ctx, recorder, cachedHash)
	if err != nil {
		return subnetRead{}, false, err
	}
	if unchanged {
		return subnetRead{state: subnetReadUnchanged}, true, nil
	}
	listed, err := call(ctx, recorder, cmdSubnet4List, nil, decodeSubnetList)
	if err != nil {
		return subnetRead{}, false, err
	}
	r.progress = &subnetDetailProgress{hash: hash, listed: listed, read: make([]subnetIdentity, 0, len(listed))}
	return subnetRead{}, false, nil
}

// discard drops the read under way, if any.
func (r *subnetDetailReader) discard() { r.progress = nil }

// getSubnetDetail sends subnet4-get for the subnet whose ID is id through
// recorder and returns what its reply says of the subnet.
func getSubnetDetail(ctx context.Context, recorder *outcomeRecorder, id uint32) (subnetDetail, error) {
	// A struct of one integer always encodes.
	arguments, _ := json.Marshal(subnetDetailQuery{ID: id})
	return call(ctx, recorder, cmdSubnet4Get, arguments, readSubnetDetail)
}
