//go:build compat

package main

// Saving the replies of the Kea under test, formatted as fixtures, so a run
// leaves Kea's replies for a unit test to reproduce a failure from, and for
// captures to be taken from.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// recordingTransport is an http.RoundTripper that sends each request through
// next and writes the reply body to dir, as asFixture formats it, in a file
// named after the request's Kea command: <command>.json for the first reply
// to it, <command>_<n>.json for its nth.
type recordingTransport struct {
	dir  string
	next http.RoundTripper

	mu sync.Mutex
	// replies counts the replies to each command so far.
	replies map[string]int
}

// newRecordingTransport returns the recordingTransport that sends through
// next and records to dir, with nothing recorded yet.
func newRecordingTransport(dir string, next http.RoundTripper) *recordingTransport {
	return &recordingTransport{dir: dir, next: next, replies: map[string]int{}}
}

// nextFileName counts one more reply to command and returns the name of the
// file it is recorded in.
func (r *recordingTransport) nextFileName(command string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.replies[command]++
	if count := r.replies[command]; count > 1 {
		return fmt.Sprintf("%s_%d.json", command, count)
	}
	return command + ".json"
}

// RoundTrip sends req through next and records the reply.
func (r *recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	command, err := keaCommand(req)
	if err != nil {
		// A RoundTripper closes the request body, also when it fails.
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, err
	}
	resp, err := r.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("read the reply to %s: %w", command, err)
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if err := os.WriteFile(filepath.Join(r.dir, r.nextFileName(command)), asFixture(body), 0o644); err != nil {
		return nil, fmt.Errorf("record the reply to %s: %w", command, err)
	}
	return resp, nil
}

// keaCommand is the command req sends, read from a copy of its body so the
// request itself is left as it was.
func keaCommand(req *http.Request) (string, error) {
	if req.GetBody == nil {
		return "", fmt.Errorf("the request to %s has no body to read the command from", req.URL.Redacted())
	}
	body, err := req.GetBody()
	if err != nil {
		return "", fmt.Errorf("copy the request body: %w", err)
	}
	defer body.Close()
	var sent struct {
		Command string `json:"command"`
	}
	if err := json.NewDecoder(body).Decode(&sent); err != nil {
		return "", fmt.Errorf("read the command from the request: %w", err)
	}
	return sent.Command, nil
}

// asFixture indents body as the fixtures in internal/kea/keatest/testdata
// are, with a final newline, or returns body unchanged when it is not JSON.
func asFixture(body []byte) []byte {
	var indented bytes.Buffer
	if err := json.Indent(&indented, body, "", "  "); err != nil {
		return body
	}
	indented.WriteByte('\n')
	return indented.Bytes()
}
