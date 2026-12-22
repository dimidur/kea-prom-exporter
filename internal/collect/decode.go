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
// returned as it is, and a reply that does not decode fails the command with
// the failure unreadable returns; recorder has recorded either failure when
// decode returns.
func decode[Decoded any](ctx context.Context, recorder *outcomeRecorder, command string) (Decoded, error) {
	var decoded Decoded
	arguments, err := recorder.Call(ctx, command, nil)
	if err != nil {
		return decoded, err
	}
	if err := json.Unmarshal(arguments, &decoded); err != nil {
		failure := unreadable(command, err)
		recorder.Fail(command, failure)
		return decoded, failure
	}
	return decoded, nil
}

// unreadable returns the failure of command whose reply's arguments could not
// be read, for the reason err, naming the command.
func unreadable(command string, err error) error {
	return fmt.Errorf("decode %s arguments: %w", command, err)
}
