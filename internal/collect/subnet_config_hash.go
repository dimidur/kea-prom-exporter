package collect

// Telling whether Kea's configuration is still the one subnet identity was
// read from.
//
// One reason to change: how a read tells Kea's configuration unchanged.

import "context"

// readConfigHash sends config-hash-get through recorder and returns the
// hash of Kea's configuration, and whether it is cachedHash; a hash never
// equals an empty cachedHash, since decodeConfigHash refuses an empty one.
func readConfigHash(ctx context.Context, recorder *outcomeRecorder, cachedHash string) (string, bool, error) {
	hash, err := call(ctx, recorder, cmdConfigHashGet, nil, decodeConfigHash)
	if err != nil {
		return "", false, err
	}
	return hash, hash == cachedHash, nil
}
