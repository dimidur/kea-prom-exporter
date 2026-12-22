package collect

// Sending a command and reading the arguments of its reply.
//
// One reason to change: how a reply's arguments are read, and what a reply
// that cannot be read does to its command.

import (
	"context"
	"encoding/json"
	"fmt"
)

// call sends command with arguments through recorder and returns the
// arguments of its reply as read reads them. A failed command's error is
// returned as it is, and a reply read cannot read fails the command with the
// failure unreadable returns; recorder has recorded either failure when call
// returns.
func call[Result any](ctx context.Context, recorder *outcomeRecorder, command string, arguments json.RawMessage,
	read func(json.RawMessage) (Result, error),
) (Result, error) {
	var none Result
	reply, err := recorder.Call(ctx, command, arguments)
	if err != nil {
		return none, err
	}
	result, err := read(reply)
	if err != nil {
		failure := unreadable(command, err)
		recorder.Fail(command, failure)
		return none, failure
	}
	return result, nil
}

// decode sends command, without arguments, through recorder and returns the
// arguments of its reply decoded as Decoded, failing as call does.
func decode[Decoded any](ctx context.Context, recorder *outcomeRecorder, command string) (Decoded, error) {
	return call(ctx, recorder, command, nil, unmarshal[Decoded])
}

// unmarshal returns arguments decoded as Decoded.
func unmarshal[Decoded any](arguments json.RawMessage) (Decoded, error) {
	var decoded Decoded
	err := json.Unmarshal(arguments, &decoded)
	return decoded, err
}

// unreadable returns the failure of command whose reply's arguments could not
// be read, for the reason err, naming the command.
func unreadable(command string, err error) error {
	return fmt.Errorf("decode %s arguments: %w", command, err)
}
