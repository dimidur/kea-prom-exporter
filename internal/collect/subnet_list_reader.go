package collect

// Reading subnet identity from subnet4-list alone.
//
// One reason to change: how subnet identity is read without user-context.

import "context"

// subnetListReader reads subnet identity from subnet4-list, every subnet's
// ID, prefix and shared network, without user-context and without a hash,
// so every read reads it whole.
type subnetListReader struct{}

// read sends subnet4-list through recorder and returns every subnet it
// lists, as subnetReader describes; one call, which nothing can leave for
// later.
func (subnetListReader) read(ctx context.Context, recorder *outcomeRecorder, _ string) (subnetRead, error) {
	subnets, err := call(ctx, recorder, cmdSubnet4List, nil, decodeSubnetList)
	if err != nil {
		return subnetRead{}, err
	}
	return subnetRead{state: subnetReadDone, subnets: subnets}, nil
}

// commands is subnet4-list, the one command a read sends.
func (subnetListReader) commands() []string { return []string{cmdSubnet4List} }
