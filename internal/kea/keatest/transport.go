package keatest

// A transport that answers in place of the network under an http.Client.
//
// One reason to change: how the stub transport answers a round trip.

import (
	"errors"
	"io"
	"net/http"
)

// ErrNoKea is the error of a Kea that cannot be reached.
var ErrNoKea = errors.New("no Kea in this test")

// StubTransport stands in for the network under an http.Client. A round trip
// shows the request to Observe, as observe describes, then fails with Err
// when it is set; otherwise it answers with Status and Body, and with
// Location as its Location header when that is set.
type StubTransport struct {
	Status   int
	Location string
	Body     io.ReadCloser
	Err      error
	Observe  func(req *http.Request)
}

// observe shows req to hook when hook is set, and hook may block, as a
// network that is slow to answer does. It returns the request context's
// error once that context is done by then, as a real transport fails.
func observe(req *http.Request, hook func(*http.Request)) error {
	if hook != nil {
		hook(req)
	}
	return req.Context().Err()
}

// RoundTrip answers req as described on StubTransport.
func (s StubTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := observe(req, s.Observe); err != nil {
		return nil, err
	}
	if s.Err != nil {
		return nil, s.Err
	}
	header := http.Header{}
	if s.Location != "" {
		header.Set("Location", s.Location)
	}
	return &http.Response{
		StatusCode: s.Status,
		Header:     header,
		Body:       s.Body,
		Request:    req,
	}, nil
}
