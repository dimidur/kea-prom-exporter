package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/logtest"
)

// The server the process runs, without a socket: its listener, the server
// itself, and how a test reads what it serves and logs.

// fakeListener is a net.Listener with no socket behind it. Accept fails with
// acceptErr when that is set, and otherwise hands out the connections dial
// makes until Close.
type fakeListener struct {
	conns     chan net.Conn
	closed    chan struct{}
	once      sync.Once
	acceptErr error
}

// newFakeListener returns an open fakeListener.
func newFakeListener() *fakeListener {
	return &fakeListener{conns: make(chan net.Conn), closed: make(chan struct{})}
}

// dial connects to whatever is accepting on l, over an in-memory pipe, and
// returns the client's end.
func (l *fakeListener) dial(t *testing.T) net.Conn {
	t.Helper()
	client, server := net.Pipe()
	t.Cleanup(func() { _ = client.Close() })
	select {
	case l.conns <- server:
		return client
	case <-time.After(testWait):
		t.Fatal("timed out waiting for the server to accept")
		return nil
	}
}

// Accept returns acceptErr when that is set, and otherwise the next
// connection dial makes, or net.ErrClosed once the listener is closed.
func (l *fakeListener) Accept() (net.Conn, error) {
	if l.acceptErr != nil {
		return nil, l.acceptErr
	}
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

// Close stops Accept handing out connections. It is safe to call more than
// once.
func (l *fakeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

// Addr is the address the listener is bound to: 127.0.0.1:9547, whatever
// address it was asked for.
func (l *fakeListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9547}
}

// fakeServer is an httpServer with no socket behind it. Serve returns
// serveResult at once when that is set, and otherwise blocks until Shutdown,
// then returns serveResultAtShutdown, or http.ErrServerClosed when that is
// nil; either way it records that it returned. Shutdown returns
// shutdownResult and records the context it was given.
type fakeServer struct {
	serveResult           error
	serveResultAtShutdown error
	shutdownResult        error
	stopped               chan struct{}

	serveReturned       bool
	shutdownCalled      bool
	shutdownDeadline    time.Time
	shutdownHadDeadline bool
	shutdownCtxErr      error
}

// newFakeServer returns a fakeServer that serves until Shutdown and shuts
// down cleanly.
func newFakeServer() *fakeServer { return &fakeServer{stopped: make(chan struct{})} }

// Serve returns as described on fakeServer.
func (s *fakeServer) Serve() error {
	defer func() { s.serveReturned = true }()
	if s.serveResult != nil {
		return s.serveResult
	}
	<-s.stopped
	if s.serveResultAtShutdown != nil {
		return s.serveResultAtShutdown
	}
	return http.ErrServerClosed
}

// Shutdown records ctx, ends Serve and returns shutdownResult.
func (s *fakeServer) Shutdown(ctx context.Context) error {
	s.shutdownCalled = true
	s.shutdownDeadline, s.shutdownHadDeadline = ctx.Deadline()
	s.shutdownCtxErr = ctx.Err()
	close(s.stopped)
	return s.shutdownResult
}

// errAcceptFailed is an accept failure of a process out of file descriptors.
var errAcceptFailed = errors.New("accept: too many open files")

// serverErrorProbe is a message written to a server's ErrorLog to find out
// where the server's own errors are logged.
const serverErrorProbe = "accept failed"

// assertServerErrorLogged fails the test unless records holds serverErrorProbe
// at level ERROR.
func assertServerErrorLogged(t *testing.T, records *logtest.Records) {
	t.Helper()
	if !records.Has(slog.LevelError, serverErrorProbe) {
		t.Errorf("logged %+v, want the server's error at level ERROR on the given logger", records.All())
	}
}

// serve runs one request through handler and returns the recorded response.
func serve(handler http.Handler, path string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	return recorder
}
