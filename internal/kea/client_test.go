package kea

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for client.go: sending a command, and what comes back from it.

// trackedBody is a response body that records whether it was closed and how
// much of it was still unread at that moment. A read after Close is what a
// real response body refuses, so only bytes consumed before Close count.
type trackedBody struct {
	*strings.Reader
	closed        bool
	unreadAtClose int
}

// newTrackedBody returns an unclosed trackedBody holding content.
func newTrackedBody(content string) *trackedBody {
	return &trackedBody{Reader: strings.NewReader(content)}
}

// Close records how much of the body was still unread the first time.
func (b *trackedBody) Close() error {
	if !b.closed {
		b.unreadAtClose = b.Len()
	}
	b.closed = true
	return nil
}

func TestCallReturnsTheArgumentsOfKeasReply(t *testing.T) {
	// A caller gets the arguments of the reply, with the envelope Kea wraps
	// them in already read and checked.

	// Arrange
	body := io.NopCloser(bytes.NewReader(keatest.Reply(t, keatest.StatusGet)))
	client := NewClient(Settings{URL: "http://kea.example/"}, keatest.StubTransport{Status: http.StatusOK, Body: body})

	// Act
	arguments, err := client.Call(t.Context(), "status-get")

	// Assert
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if want := keatest.Arguments(t, keatest.StatusGet); !bytes.Equal(arguments, want) {
		t.Errorf("Call = %s, want the reply's arguments %s", arguments, want)
	}
}

func TestCommandIsValidJSONWhateverTheServiceName(t *testing.T) {
	// The service name reaches the wire from a flag. Formatted into a string,
	// a quote in it would change the command actually sent.

	// Arrange
	client := NewClient(Settings{URL: "http://kea.example/", Service: `dhcp4","injected":"`}, nil)

	// Act
	req, cancel, err := client.newRequest(t.Context(), "status-get")
	if err != nil {
		t.Fatalf("newRequest: %v", err)
	}
	defer cancel()
	body, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}

	// Assert
	var got requestBody
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("request body is not valid JSON: %v (%s)", err, body)
	}
	if got.Command != "status-get" {
		t.Errorf("command = %q, want status-get", got.Command)
	}
	if len(got.Service) != 1 || got.Service[0] != `dhcp4","injected":"` {
		t.Errorf("service = %q, want the literal flag value carried as one element", got.Service)
	}
}

func TestMalformedURLFailsTheCallBeforeAnythingIsSent(t *testing.T) {
	// --kea-url is not parsed until the first scrape, so a typo in it must
	// surface as a failed command that says what went wrong, without
	// anything being sent.

	// Arrange
	var sent bool
	transport := keatest.StubTransport{Err: keatest.ErrNoKea, Observe: func(*http.Request) { sent = true }}
	client := NewClient(Settings{URL: "://no-scheme", Service: "dhcp4"}, transport)

	// Act
	_, err := client.Call(t.Context(), "status-get")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "build request") {
		t.Errorf("Call error = %v, want it to report the unusable URL", err)
	}
	if sent {
		t.Error("a request was sent although the URL could not be used")
	}
}

func TestRequestIsPostedAsJSONUnderItsOwnDeadline(t *testing.T) {
	// Kea's control socket takes a JSON POST, and each command must carry a
	// deadline even when the caller's context has none, or a hung socket
	// holds the scrape forever.

	// Arrange
	client := NewClient(Settings{URL: "http://kea.example/", Service: "dhcp4", Timeout: time.Minute}, nil)
	before := time.Now()

	// Act
	req, cancel, err := client.newRequest(t.Context(), "status-get")
	if err != nil {
		t.Fatalf("newRequest: %v", err)
	}
	defer cancel()

	// Assert
	if req.Method != http.MethodPost || req.URL.String() != "http://kea.example/" {
		t.Errorf("request = %s %s, want POST to the configured URL", req.Method, req.URL)
	}
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	deadline, ok := req.Context().Deadline()
	if !ok {
		t.Fatal("request has no deadline")
	}
	if remaining := deadline.Sub(before); remaining < time.Minute || remaining > time.Minute+time.Second {
		t.Errorf("deadline is %v after the call, want the configured minute", remaining)
	}
}

func TestCallersCancellationReachesTheRequest(t *testing.T) {
	// The request's deadline is layered on the caller's context, not on a
	// fresh one, so a caller that gives up stops the request with it.

	// Arrange
	client := NewClient(Settings{URL: "http://kea.example/", Service: "dhcp4", Timeout: time.Minute}, nil)
	parent, cancelParent := context.WithCancel(t.Context())
	req, cancel, err := client.newRequest(parent, "status-get")
	if err != nil {
		t.Fatalf("newRequest: %v", err)
	}
	defer cancel()

	// Act
	cancelParent()

	// Assert
	if req.Context().Err() == nil {
		t.Error("the request outlived its caller's cancellation")
	}
}

func TestTransportFailureNamesTheCommand(t *testing.T) {
	// A refused connection or a timeout never reaches interpretResponse, so
	// Call itself must say which command failed and why; it is all the log
	// shows for a Kea that is down.

	// Arrange
	refused := errors.New("connection refused")
	client := NewClient(Settings{URL: "http://kea.example/"}, keatest.StubTransport{Err: refused})

	// Act
	_, err := client.Call(t.Context(), "status-get")

	// Assert
	if !errors.Is(err, refused) {
		t.Errorf("Call error = %v, want it to wrap the transport's error", err)
	}
	if err == nil || !strings.Contains(err.Error(), "status-get") {
		t.Errorf("Call error = %v, want it to name status-get", err)
	}
}

func TestCallDrainsAndClosesTheReply(t *testing.T) {
	// The JSON decoder stops after the first value, and a body left unread or
	// unclosed keeps its connection out of the pool, so every scrape would
	// open a new one to Kea's control socket.

	// Arrange: more trailing bytes than the decoder's first read takes, and
	// no more than drainLimit, so only the drain can consume them.
	body := newTrackedBody(`[{"result":0,"arguments":{}}]` + strings.Repeat(" ", drainLimit))
	client := NewClient(Settings{URL: "http://kea.example/"}, keatest.StubTransport{Status: http.StatusOK, Body: body})

	// Act
	_, err := client.Call(t.Context(), "status-get")

	// Assert
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !body.closed {
		t.Fatal("the reply body was not closed")
	}
	if body.unreadAtClose != 0 {
		t.Errorf("%d bytes of the reply were still unread when it was closed", body.unreadAtClose)
	}
}

func TestARefusedCallCarriesKeasStatusAndExplanation(t *testing.T) {
	// Call only sends and receives; what the reply means is
	// interpretResponse's decision, so the status and body Kea answered with
	// must reach it unchanged.

	// Arrange
	body := newTrackedBody("credentials rejected\n")
	client := NewClient(Settings{URL: "http://kea.example/"}, keatest.StubTransport{Status: http.StatusUnauthorized, Body: body})

	// Act
	_, err := client.Call(t.Context(), "status-get")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") || !strings.Contains(err.Error(), "credentials rejected") {
		t.Errorf("Call error = %v, want the 401 and Kea's explanation", err)
	}
}

func TestTimeoutFallsBackRatherThanExpiringImmediately(t *testing.T) {
	// A zero timeout is not "no limit": context.WithTimeout(ctx, 0) is a
	// deadline already past, so every call would fail before being sent. The
	// fallback is what stops an unset field doing that, and naming the
	// constant lets this pin the value rather than the presence of a branch.
	cases := []struct {
		name string
		in   time.Duration
		want time.Duration
	}{
		{"unset", 0, DefaultTimeout},
		{"negative", -time.Second, DefaultTimeout},
		{"configured", 2 * time.Second, 2 * time.Second},
		// The boundary: one nanosecond is a real setting, however useless.
		{"smallest positive", time.Nanosecond, time.Nanosecond},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			settings := Settings{Timeout: testCase.in}

			// Act
			got := settings.CommandTimeout()

			// Assert
			if got != testCase.want {
				t.Errorf("CommandTimeout() with Timeout %v = %v, want %v", testCase.in, got, testCase.want)
			}
		})
	}
}

func TestNewClientCarriesItsSettingsAndABackstop(t *testing.T) {
	// The settings and the transport must reach the client unchanged, and the
	// HTTP client's own limit must outlast the per-command deadline: a zero
	// there would mean no limit at all for anything the deadline does not
	// cover.
	tests := []struct {
		name        string
		timeout     time.Duration
		wantTimeout time.Duration
	}{
		{"configured timeout", 3 * time.Second, 6 * time.Second},
		{"unset timeout", 0, 2 * DefaultTimeout},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			settings := Settings{
				URL:      "http://kea.example:8001/",
				User:     "exporter",
				Password: "kea-password",
				Service:  "dhcp4",
				Timeout:  testCase.timeout,
			}
			transport := &keatest.StubTransport{Status: http.StatusOK}

			// Act
			client := NewClient(settings, transport)

			// Assert
			if client.httpClient == nil || client.httpClient.Timeout != testCase.wantTimeout {
				t.Fatalf("HTTP client = %+v, want a Timeout of %v", client.httpClient, testCase.wantTimeout)
			}
			if client.httpClient.Transport != transport {
				t.Errorf("transport = %v, want the one passed in", client.httpClient.Transport)
			}
			if client.settings != settings {
				t.Errorf("settings = %+v, want %+v carried unchanged", client.settings, settings)
			}
		})
	}
}

func TestBasicAuthIsSentOnlyWhenAUserIsConfigured(t *testing.T) {
	// The configured credentials must reach Kea, or every scrape fails with a
	// 401; with no user configured, no Authorization header is sent at all.
	cases := []struct {
		name     string
		user     string
		password string
		wantAuth bool
	}{
		{"credentials configured", "kea", "kea-password", true},
		{"no user means no auth header", "", "kea-password", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			client := NewClient(Settings{URL: "http://kea.example/", User: testCase.user, Password: testCase.password}, nil)

			// Act
			req, cancel, err := client.newRequest(t.Context(), "status-get")
			if err != nil {
				t.Fatalf("newRequest: %v", err)
			}
			defer cancel()

			// Assert
			gotUser, gotPassword, gotAuth := req.BasicAuth()
			if gotAuth != testCase.wantAuth {
				t.Errorf("basic auth present = %v, want %v", gotAuth, testCase.wantAuth)
			}
			if gotAuth && (gotUser != testCase.user || gotPassword != testCase.password) {
				t.Errorf("credentials = %q/%q, want %q/%q", gotUser, gotPassword, testCase.user, testCase.password)
			}
		})
	}
}
