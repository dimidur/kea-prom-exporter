package keatest

// A Kea control socket that answers each command over HTTP with its captured
// reply.
//
// One reason to change: how the fake control socket answers a command.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
)

// ControlSocket stands in for Kea's HTTP control socket under an http.Client.
// It answers each control command with the reply Replies holds for it, the
// whole reply as Kea sends it, envelope included, and a command it holds no
// reply for as Kea 3.2.1 answers a command it does not support. Each request
// is shown to Observe first, as StubTransport shows it.
type ControlSocket struct {
	Replies map[string][]byte
	Observe func(req *http.Request)
}

// HealthyControlSocket returns a ControlSocket that answers each command of
// HealthyCaptures with its capture. A capture that cannot be read fails t.
func HealthyControlSocket(t testing.TB) ControlSocket {
	t.Helper()
	replies := map[string][]byte{}
	for command, capture := range HealthyCaptures() {
		replies[command] = Reply(t, capture)
	}
	return ControlSocket{Replies: replies}
}

// HungControlSocket returns a ControlSocket that never answers: each request
// waits until its context is done, and fails with the context's error.
func HungControlSocket() ControlSocket {
	return ControlSocket{Observe: func(req *http.Request) { <-req.Context().Done() }}
}

// RoundTrip answers req as described on ControlSocket.
func (s ControlSocket) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := observe(req, s.Observe); err != nil {
		return nil, err
	}
	var body struct {
		Command string `json:"command"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("fake control socket: read the request: %w", err)
	}
	reply, ok := s.Replies[body.Command]
	if !ok {
		reply = fmt.Appendf(nil, `[ { "result": 2, "text": "'%s' command not supported." } ]`, body.Command)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(reply)),
		Request:    req,
	}, nil
}
