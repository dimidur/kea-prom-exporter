package collect

// Reading subnet identity with user-context: subnet4-list, then a subnet4-get
// for each subnet, which go on over as many rounds as their time needs.
//
// One reason to change: how subnet identity with user-context is read and
// resumed.

import (
	"context"
	"encoding/json"
)

// subnetDetailReader reads subnet identity with user-context: once
// config-hash-get says the configuration is not the one the cached identity
// was read from, subnet4-list, then a subnet4-get for each subnet listed,
// left as the read's calls, as subnetDetailCalls describes. A read whose
// calls are not all sent, cut short by a round's deadline or stopped by a
// failed call, goes on from the subnet it stopped at the next time, on the
// configuration it began on; a later hash shows any change since. Only one
// read may run at a time. The zero value has no read under way.
type subnetDetailReader struct {
	// cursor is nil while no read is under way.
	cursor *subnetDetailCursor
}

// subnetDetailQuery is the arguments subnet4-get takes to return one subnet.
type subnetDetailQuery struct {
	ID uint32 `json:"id"`
}

// read goes on with the read under way, or begins one as the reader
// describes, and returns it, as subnetReader describes: pending with its
// calls while a subnet's detail is left to read, done once none is.
func (r *subnetDetailReader) read(ctx context.Context, recorder *outcomeRecorder, cachedHash string) (subnetRead, error) {
	if r.cursor == nil {
		begun, err := r.begin(ctx, recorder, cachedHash)
		if err != nil || begun.state == subnetReadUnchanged {
			return begun, err
		}
	}
	return r.underWay(), nil
}

// begin sends config-hash-get through recorder and, when the hash is not
// cachedHash, subnet4-list, and puts a read of the subnets listed under
// way; it returns the read that found the hash unchanged when it is
// cachedHash, and otherwise the zero read, the read under way being the
// reader's to report.
func (r *subnetDetailReader) begin(ctx context.Context, recorder *outcomeRecorder, cachedHash string) (subnetRead, error) {
	hash, unchanged, err := readConfigHash(ctx, recorder, cachedHash)
	if err != nil {
		return subnetRead{}, err
	}
	if unchanged {
		return subnetRead{state: subnetReadUnchanged}, nil
	}
	listed, err := call(ctx, recorder, cmdSubnet4List, nil, decodeSubnetList)
	if err != nil {
		return subnetRead{}, err
	}
	r.cursor = newSubnetDetailCursor(hash, listed)
	return subnetRead{}, nil
}

// underWay returns the read under way as it stands: pending with its calls
// while a subnet's detail is unread; done once none is, the read dropped,
// so the reader holds no subnet beyond the result.
func (r *subnetDetailReader) underWay() subnetRead {
	if !r.cursor.done() {
		return subnetRead{state: subnetReadPending, calls: subnetDetailCalls{reader: r}}
	}
	read := r.cursor.result()
	r.discard()
	return read
}

// commands are config-hash-get, subnet4-list and subnet4-get, the commands
// a read and its calls may send.
func (*subnetDetailReader) commands() []string {
	return []string{cmdConfigHashGet, cmdSubnet4List, cmdSubnet4Get}
}

// discard drops the read under way, if any.
func (r *subnetDetailReader) discard() { r.cursor = nil }

// subnetDetailCalls are the subnet4-get calls of the read under way of its
// reader, one for each listed subnet whose detail is unread.
type subnetDetailCalls struct {
	reader *subnetDetailReader
}

// sendNext sends subnet4-get for the next subnet whose detail is unread
// and returns the read as it then stands, as the reader's underWay does; a
// call that fails leaves the read at that subnet, so it goes on from it.
func (c subnetDetailCalls) sendNext(ctx context.Context, recorder *outcomeRecorder) (subnetRead, error) {
	cursor := c.reader.cursor
	detail, err := getSubnetDetail(ctx, recorder, cursor.next())
	if err != nil {
		return subnetRead{}, err
	}
	cursor.advance(detail)
	return c.reader.underWay(), nil
}

// getSubnetDetail sends subnet4-get for the subnet whose ID is id through
// recorder and returns what its reply says of the subnet.
func getSubnetDetail(ctx context.Context, recorder *outcomeRecorder, id uint32) (subnetDetail, error) {
	// A struct of one integer always encodes.
	arguments, _ := json.Marshal(subnetDetailQuery{ID: id})
	return call(ctx, recorder, cmdSubnet4Get, arguments, readSubnetDetail)
}
