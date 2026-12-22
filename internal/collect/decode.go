package collect

// Decoding the arguments of a command's reply.
//
// One reason to change: how a reply's arguments are decoded.

import (
	"context"
	"encoding/json"
	"fmt"
)

// decode sends command, without arguments, through recorder and returns the
// arguments of its reply decoded as Decoded. A failed command's error is
// returned as it is, and a reply that does not decode fails the command as
// failUnreadable does; recorder has recorded either failure when decode
// returns.
func decode[Decoded any](ctx context.Context, recorder *outcomeRecorder, command string) (Decoded, error) {
	var decoded Decoded
	arguments, err := recorder.Call(ctx, command, nil)
	if err != nil {
		return decoded, err
	}
	if err := json.Unmarshal(arguments, &decoded); err != nil {
		return decoded, failUnreadable(recorder, command, err)
	}
	return decoded, nil
}

// failUnreadable records in recorder that command failed because its reply's
// arguments could not be read, for the reason err, and returns that failure,
// which names the command.
func failUnreadable(recorder *outcomeRecorder, command string, err error) error {
	failure := fmt.Errorf("decode %s arguments: %w", command, err)
	recorder.Fail(command, failure)
	return failure
}
