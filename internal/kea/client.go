// Package kea is a client for Kea's HTTP control socket: it sends one
// control command and returns the arguments of Kea's reply. It also names
// the Kea service the exporter supports, and the namespace of the metrics
// that describe it.
package kea

// Sending a control command to Kea: the request, its authentication and its
// deadline.
//
// One reason to change: how a command reaches Kea. What counts as Kea's reply
// is envelope.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// DefaultTimeout is how long a command may take when the timeout set is zero
// or negative. Either of those on context.WithTimeout is a deadline already
// past, so this is not a "no limit" fallback: it is what stops such a setting
// turning every call into an instant failure.
const DefaultTimeout = 5 * time.Second

// drainLimit is the most of a reply left unread that a call reads away before
// closing it, so its connection can be reused.
const drainLimit = 512

// Settings is how to reach one Kea control socket.
type Settings struct {
	URL      string
	User     string
	Password string
	Service  string
	Timeout  time.Duration
}

// CommandTimeout is how long one command may take: Timeout, or DefaultTimeout
// when that is zero or negative. It is the one place that fallback is
// decided, so a command's deadline and anything a caller bounds by it cannot
// disagree about what a zero timeout means.
func (s Settings) CommandTimeout() time.Duration {
	if s.Timeout <= 0 {
		return DefaultTimeout
	}
	return s.Timeout
}

// Client sends control commands to one Kea control socket. Each call bounds
// itself with a deadline of its own, so a caller passes a context without
// one, and a slow command cannot eat into the time of the next.
type Client struct {
	settings   Settings
	httpClient *http.Client
}

// NewClient returns a client for settings whose requests go through
// transport; nil means http.DefaultTransport. The command timeout bounds each
// command, and the HTTP client's limit is twice that, a backstop for anything
// the per-command deadline does not cover.
func NewClient(settings Settings, transport http.RoundTripper) *Client {
	return &Client{
		settings:   settings,
		httpClient: &http.Client{Transport: transport, Timeout: 2 * settings.CommandTimeout()},
	}
}

// requestBody is marshalled rather than formatted into a string. The service
// name comes from the settings, and hand-built JSON would let a stray quote
// change the command actually sent.
type requestBody struct {
	Command string   `json:"command"`
	Service []string `json:"service"`
}

// Call sends command to Kea and returns the arguments of its reply, as
// interpretResponse reads it.
func (c *Client) Call(ctx context.Context, command string) (json.RawMessage, error) {
	req, cancel, err := c.newRequest(ctx, command)
	if err != nil {
		return nil, err
	}
	defer cancel()
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("kea call %q: %w", command, err)
	}
	defer func() {
		// Drain before closing so the connection can be reused: the JSON
		// decoder stops after the first value and may leave bytes behind.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, drainLimit))
		_ = resp.Body.Close()
	}()
	first, err := interpretResponse(command, resp.StatusCode, resp.Body)
	if err != nil {
		return nil, err
	}
	return first.Arguments, nil
}

// newRequest builds the request that sends command to Kea, under a deadline of
// its own. The caller calls cancel once the reply has been read.
func (c *Client) newRequest(ctx context.Context, command string) (*http.Request, context.CancelFunc, error) {
	// Marshal cannot fail here: every field of requestBody is a string or a
	// []string.
	body, _ := json.Marshal(requestBody{Command: command, Service: []string{c.settings.Service}})

	ctx, cancel := context.WithTimeout(ctx, c.settings.CommandTimeout())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.settings.URL, bytes.NewReader(body))
	if err != nil {
		cancel()
		return nil, nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.settings.User != "" {
		req.SetBasicAuth(c.settings.User, c.settings.Password)
	}
	return req, cancel, nil
}
