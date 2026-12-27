// Package kea is a client for Kea's HTTP control socket: it sends one
// control command and returns the arguments of Kea's reply.
package kea

// Sending a control command to Kea: the request, its authentication and its
// time limit.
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

// drainLimit is the most of a reply left unread that a call reads away before
// closing it, so its connection can be reused.
const drainLimit = 512

// Settings is how to reach one Kea control socket. URL is already parsed, and
// the client never parses it again. User and Password are the credentials,
// sent as basic auth when User is set. URL is to hold none, since
// url.Userinfo prints its password, and NewClient drops any it holds. Timeout
// is the longest one command may take, whatever the context it is sent
// under; zero or less is no limit, as for http.Client.
type Settings struct {
	URL      url.URL
	User     string
	Password Password
	Service  string
	Timeout  time.Duration
}

// Client sends control commands to one Kea control socket. Each call ends by
// the deadline of the context it is given, or by the client's timeout,
// whichever comes first.
type Client struct {
	settings   Settings
	httpClient *http.Client
}

// NewClient returns a client for settings whose requests go through
// transport; nil means http.DefaultTransport. Credentials in the settings'
// URL are dropped: the client sends only User and Password, and holds nothing
// that prints a password. An empty port is trimmed from the URL's host, as
// http.NewRequestWithContext trims one. The client follows no redirect, so
// no request goes to any other URL.
func NewClient(settings Settings, transport http.RoundTripper) *Client {
	settings.URL.User = nil
	settings.URL.Host = strings.TrimSuffix(settings.URL.Host, ":")
	return &Client{
		settings:   settings,
		httpClient: &http.Client{Transport: transport, Timeout: settings.Timeout, CheckRedirect: keepRedirect},
	}
}

// keepRedirect is an http.Client's CheckRedirect that returns the redirect
// itself as the response. Following one would send the credentials on to any
// port of the same host or a subdomain of it, even from https to http, and a
// 307 or 308 would send the command to any host.
func keepRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// requestBody is the JSON body of a control-command request: the command, the
// services it is sent to, and the command's arguments, left out when there
// are none.
type requestBody struct {
	Command   string          `json:"command"`
	Service   []string        `json:"service"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// Call sends command to Kea with arguments, none when they are nil, under
// ctx, and returns the arguments of its reply, as decodeReply reads it. A
// request that fails is reported by its cause alone, without the *url.Error
// around it, which names the URL.
func (c *Client) Call(ctx context.Context, command string, arguments json.RawMessage) (json.RawMessage, error) {
	req, err := c.newRequest(ctx, command, arguments)
	if err != nil {
		return nil, fmt.Errorf("kea call %q: encode the arguments: %w", command, err)
	}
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

// newRequest builds the request that sends command with arguments to Kea
// under ctx. It fails only when arguments are not valid JSON.
func (c *Client) newRequest(ctx context.Context, command string, arguments json.RawMessage) (*http.Request, error) {
	// Marshalled rather than formatted into a string, so a quote in the
	// service name cannot change the command sent.
	body, err := json.Marshal(requestBody{Command: command, Service: []string{c.settings.Service}, Arguments: arguments})
	if err != nil {
		return nil, err
	}

	// NewRequestWithContext fails only on an invalid method, a nil context
	// or a URL that does not parse: the method is a constant, a caller's
	// context is never nil, and "" parses. A copy of the client's URL
	// replaces that empty one, so the URL is never parsed again.
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "", bytes.NewReader(body))
	target := c.settings.URL
	req.URL, req.Host = &target, target.Host
	req.Header.Set("Content-Type", "application/json")
	if c.settings.User != "" {
		req.SetBasicAuth(c.settings.User, c.settings.Password.reveal())
	}
	return req, nil
}
