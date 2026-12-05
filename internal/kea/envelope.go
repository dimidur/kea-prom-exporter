package kea

// The envelope every reply of Kea's control socket comes in, and what counts
// as a failed command.
//
// One reason to change: the shape of Kea's reply envelope.

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// response is the shape of a single element in Kea's response array.
// Kea wraps every command response in an array, with one entry per service
// the command was forwarded to.
type response struct {
	Result    int             `json:"result"`
	Text      string          `json:"text,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// errBodyLimit caps how much of an error response is quoted back. Kea
// explains 400/401/403 in the body, and a bare "HTTP 401" is the least
// useful possible message for the most common misconfiguration.
const errBodyLimit = 512

// interpretResponse reads Kea's reply to command: the HTTP status and body it
// answered with. It returns the reply's first response, or an error saying
// why there is no usable one.
func interpretResponse(command string, status int, body io.Reader) (*response, error) {
	if status < 200 || status > 299 {
		detail, _ := io.ReadAll(io.LimitReader(body, errBodyLimit))
		if explanation := strings.TrimSpace(string(detail)); explanation != "" {
			return nil, fmt.Errorf("kea call %q: HTTP %d: %s", command, status, explanation)
		}
		return nil, fmt.Errorf("kea call %q: HTTP %d", command, status)
	}

	var replies []response
	if err := json.NewDecoder(body).Decode(&replies); err != nil {
		return nil, fmt.Errorf("decode response for %q: %w", command, err)
	}
	if len(replies) == 0 {
		return nil, fmt.Errorf("empty response array for %q", command)
	}
	first := replies[0]
	if first.Result != 0 {
		return nil, fmt.Errorf("kea %q returned result=%d: %s", command, first.Result, first.Text)
	}
	return &first, nil
}
