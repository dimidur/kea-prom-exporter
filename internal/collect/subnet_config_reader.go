package collect

// Reading subnet identity out of Kea's whole configuration, when its hash
// says it changed.
//
// One reason to change: how subnet identity is read without the
// subnet_cmds hook.

import "context"

// subnetConfigReader reads subnet identity out of config-get, Kea's whole
// configuration, once config-hash-get says it is not the one the cached
// identity was read from. Only the identity is kept of the configuration.
type subnetConfigReader struct{}

// read sends config-hash-get through recorder and, when the hash is not
// cachedHash, config-get, and returns every configured subnet with the hash
// config-get returned, as subnetReader describes; at most two calls, which
// nothing can leave for later.
func (subnetConfigReader) read(ctx context.Context, recorder *outcomeRecorder, cachedHash string) (subnetRead, error) {
	_, unchanged, err := readConfigHash(ctx, recorder, cachedHash)
	if err != nil {
		return subnetRead{}, err
	}
	if unchanged {
		return subnetRead{state: subnetReadUnchanged}, nil
	}
	config, err := call(ctx, recorder, cmdConfigGet, nil, decodeConfigSubnets)
	if err != nil {
		return subnetRead{}, err
	}
	return subnetRead{state: subnetReadDone, subnets: config.subnets, hash: config.hash}, nil
}

// commands are config-hash-get and config-get, the commands a read may
// send.
func (subnetConfigReader) commands() []string { return []string{cmdConfigHashGet, cmdConfigGet} }
