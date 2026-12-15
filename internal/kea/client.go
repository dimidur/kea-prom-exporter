// Package kea is a client for Kea's HTTP control socket: it sends one
// control command and returns the arguments of Kea's reply.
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
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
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

// Settings is how to reach one Kea control socket. URL is already parsed, and
// the client never parses it again. User and Password are the credentials,
// sent as basic auth when User is set. URL is to hold none, since
// url.Userinfo prints its password, and NewClient drops any it holds.
type Settings struct {
	URL      url.URL
	User     string
	Password Password
	Service  string
	Timeout  time.Duration
}

// CommandTimeout is how long one command may take: Timeout, or DefaultTimeout
// when that is zero or negative.
func (s Settings) CommandTimeout() time.Duration {
	if s.Timeout <= 0 {
		return DefaultTimeout
	}
	return s.Timeout
}

// Client sends control commands to one Kea control socket, bounding each
// call with a deadline of its own.
type Client struct {
	settings   Settings
	httpClient *http.Client
}

// NewClient returns a client for settings whose requests go through
// transport; nil means http.DefaultTransport. The command timeout bounds each
// command, and the HTTP client's limit is twice that, a backstop for anything
// the per-command deadline does not cover. Credentials in the settings' URL
// are dropped: the client sends only User and Password, and holds nothing
// that prints a password. An empty port is trimmed from the URL's host, as
// http.NewRequestWithContext trims one.
func NewClient(settings Settings, transport http.RoundTripper) *Client {
	settings.URL.User = nil
	settings.URL.Host = strings.TrimSuffix(settings.URL.Host, ":")
	return &Client{
		settings:   settings,
		httpClient: &http.Client{Transport: transport, Timeout: 2 * settings.CommandTimeout()},
	}
}

// requestBody is the JSON body of a control-command request: the command and
// the services it is sent to.
type requestBody struct {
	Command string   `json:"command"`
	Service []string `json:"service"`
}

// Call sends command to Kea and returns the arguments of its reply, as
// decodeReply reads it. A request that fails is reported by its cause alone,
// without the *url.Error around it, which names the URL.
func (c *Client) Call(ctx context.Context, command string) (json.RawMessage, error) {
	req, cancel := c.newRequest(ctx, command)
	defer cancel()
	resp, err := c.httpClient.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return nil, fmt.Errorf("kea call %q: POST to the control socket: %w", command, err)
	}
	defer func() {
		// Drain before closing so the connection can be reused: the JSON
		// decoder stops after the first value and may leave bytes behind.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, drainLimit))
		_ = resp.Body.Close()
	}()
	first, err := decodeReply(command, resp.StatusCode, resp.Body)
	if err != nil {
		return nil, err
	}
	return first.Arguments, nil
}

// newRequest builds the request that sends command to Kea, under a deadline of
// its own. The caller calls cancel once the reply has been read.
func (c *Client) newRequest(ctx context.Context, command string) (*http.Request, context.CancelFunc) {
	// Marshalled rather than formatted into a string, so a quote in the
	// service name cannot change the command sent. Marshal cannot fail here:
	// every field of requestBody is a string or a []string.
	body, _ := json.Marshal(requestBody{Command: command, Service: []string{c.settings.Service}})

	ctx, cancel := context.WithTimeout(ctx, c.settings.CommandTimeout())
	// NewRequestWithContext fails only on an invalid method, a nil context
	// or a URL that does not parse: the method is a constant, WithTimeout
	// never returns nil, and "" parses. A copy of the client's URL replaces
	// that empty one, so the URL is never parsed again.
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "", bytes.NewReader(body))
	target := c.settings.URL
	req.URL, req.Host = &target, target.Host
	req.Header.Set("Content-Type", "application/json")
	if c.settings.User != "" {
		req.SetBasicAuth(c.settings.User, c.settings.Password.reveal())
	}
	return req, cancel
}
