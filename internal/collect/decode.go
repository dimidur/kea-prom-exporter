package collect

// Decoding the arguments of a command's reply.
//
// One reason to change: how a reply's arguments are decoded.

import (
	"context"
	"encoding/json"
	"fmt"
)

// decode sends command and returns the arguments of its reply decoded as
// Decoded. The error of a failed command is returned as it is.
func decode[Decoded any](ctx context.Context, command Command) (Decoded, error) {
	var decoded Decoded
	arguments, err := command.Send(ctx)
	if err != nil {
		return decoded, err
	}
	if err := json.Unmarshal(arguments, &decoded); err != nil {
		return decoded, fmt.Errorf("decode %s arguments: %w", command.Name(), err)
	}
	return decoded, nil
}
