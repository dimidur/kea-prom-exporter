package kea

// The envelope every reply of Kea's control socket comes in, and what counts
// as a failed command.
//
// One reason to change: the shape of Kea's reply envelope.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// response is the shape of a single element in Kea's response array.
// Kea wraps every command response in an array, with one entry per service
// the command was forwarded to.
type response struct {
	Result    int             `json:"result"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// resultCode is the result of a control command, as Kea's control channel
// defines it in src/lib/cc/command_interpreter.h.
type resultCode int

// The result codes Kea defines.
const (
	resultSuccess resultCode = iota
	resultError
	resultCommandUnsupported
	resultEmpty
	resultConflict
	resultFatal

	resultCodeCount
)

// resultNames describes each result code Kea defines.
var resultNames = [resultCodeCount]string{"success", "error", "command unsupported", "empty", "conflict", "fatal error"}

// String describes the result code, or says it is not one Kea defines.
func (r resultCode) String() string {
	if r < 0 || r >= resultCodeCount {
		return "not a code Kea defines"
	}
	return resultNames[r]
}

// decodeReply reads Kea's reply to command: the HTTP status and body it
// answered with. It returns the reply's first response, or an error saying
// why there is no usable one. The error reports what happened, by fixed
// descriptions of the status, the result code or the kind of body, and
// carries nothing the peer sent: a peer that is not Kea, such as a proxy,
// may echo the request back, credentials and all. A body that could not be
// read to the end is reported by the read's own error, such as the
// cancellation of the call's context, which callers tell apart by type.
func decodeReply(command string, status int, body io.Reader) (*response, error) {
	if status < 200 || status > 299 {
		if description := http.StatusText(status); description != "" {
			return nil, fmt.Errorf("kea call %q: HTTP %d (%s)", command, status, description)
		}
		return nil, fmt.Errorf("kea call %q: HTTP %d", command, status)
	}

	var replies []response
	if err := json.NewDecoder(body).Decode(&replies); err != nil {
		if description, ok := decodeFailure(err); ok {
			return nil, fmt.Errorf("kea call %q: %s", command, description)
		}
		return nil, fmt.Errorf("kea call %q: reading the reply: %w", command, err)
	}
	if len(replies) == 0 {
		return nil, fmt.Errorf("empty response array for %q", command)
	}
	first := replies[0]
	if code := resultCode(first.Result); code != resultSuccess {
		return nil, fmt.Errorf("kea %q returned result=%d (%s)", command, first.Result, code)
	}
	return &first, nil
}

// decodeFailure describes why a reply did not decode, by the kind of error
// alone: json's errors quote the reply. It is false for an error that is not
// the decoder's own, which came from reading the reply.
func decodeFailure(err error) (string, bool) {
	var (
		typeErr   *json.UnmarshalTypeError
		syntaxErr *json.SyntaxError
	)
	switch {
	case errors.Is(err, io.EOF):
		return "empty reply", true
	case errors.As(err, &typeErr):
		return "reply is not a list of results", true
	case errors.As(err, &syntaxErr), errors.Is(err, io.ErrUnexpectedEOF):
		return "reply is not valid JSON", true
	default:
		return "", false
	}
}
