package keatest

// A transport that answers in place of the network under an http.Client.
//
// One reason to change: what a test needs the network to do.

import (
	"errors"
	"io"
	"net/http"
)

// ErrNoKea is what a StubTransport set up to fail fails with in a test that
// has no Kea at all.
var ErrNoKea = errors.New("no Kea in this test")

// StubTransport stands in for the network under an http.Client. A round trip
// shows the request to Observe when that is set, then fails with the request
// context's error once that context is done, as a real transport does, and
// with Err when it is set; otherwise it answers with Status and Body.
type StubTransport struct {
	Status  int
	Body    io.ReadCloser
	Err     error
	Observe func(req *http.Request)
}

// RoundTrip answers req as described on StubTransport.
func (s StubTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if s.Observe != nil {
		s.Observe(req)
	}
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	if s.Err != nil {
		return nil, s.Err
	}
	return &http.Response{
		StatusCode: s.Status,
		Header:     http.Header{},
		Body:       s.Body,
		Request:    req,
	}, nil
}
