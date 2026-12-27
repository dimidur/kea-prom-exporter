package kea

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for client.go: sending a command, and what comes back from it.

// keaExample is the URL of a Kea control socket, as parsed from
// "http://kea.example/".
var keaExample = url.URL{Scheme: "http", Host: "kea.example", Path: "/"}

// parsedURL is raw parsed, failing the test if it does not parse.
func parsedURL(t *testing.T, raw string) url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return *parsed
}

// requestFor is the request client builds to send command without arguments
// under ctx, failing the test if it cannot be built.
func requestFor(t *testing.T, client *Client, ctx context.Context, command string) *http.Request {
	t.Helper()
	req, err := client.newRequest(ctx, command, nil)
	if err != nil {
		t.Fatalf("newRequest(%q): %v", command, err)
	}
	return req
}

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
	client := NewClient(Settings{URL: keaExample}, keatest.StubTransport{Status: http.StatusOK, Body: body})

	// Act
	arguments, err := client.Call(t.Context(), "status-get", nil)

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
	client := NewClient(Settings{URL: keaExample, Service: `dhcp4","injected":"`}, nil)

	// Act
	req := requestFor(t, client, t.Context(), "status-get")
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

func TestACommandCarriesItsArgumentsAndLeavesThemOutWhenThereAreNone(t *testing.T) {
	// A command such as lease4-get-page is told what to return in its
	// arguments; a command without them is sent with no arguments member.
	tests := []struct {
		name      string
		arguments json.RawMessage
		want      string
	}{
		{"with arguments", json.RawMessage(`{"from":"start","limit":2}`), `{"from":"start","limit":2}`},
		{"without", nil, ""},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			client := NewClient(Settings{URL: keaExample, Service: "dhcp4"}, nil)

			// Act
			req, err := client.newRequest(t.Context(), "lease4-get-page", testCase.arguments)

			// Assert
			if err != nil {
				t.Fatalf("newRequest: %v", err)
			}
			var body map[string]json.RawMessage
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatalf("request body is not valid JSON: %v", err)
			}
			if got := string(body["arguments"]); got != testCase.want {
				t.Errorf("arguments = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestACommandWhoseArgumentsAreNotJSONIsNotSent(t *testing.T) {
	// Arguments come from the exporter's own code; ones that are not JSON
	// fail the call before anything reaches Kea, naming the command.

	// Arrange
	sent := false
	client := NewClient(Settings{URL: keaExample, Service: "dhcp4"}, keatest.StubTransport{
		Status: http.StatusOK, Observe: func(*http.Request) { sent = true },
	})

	// Act
	_, err := client.Call(t.Context(), "lease4-get-page", json.RawMessage(`{"from":`))

	// Assert
	if err == nil || !strings.HasPrefix(err.Error(), `kea call "lease4-get-page": encode the arguments: `) {
		t.Errorf("Call = %v, want an encoding failure naming the command", err)
	}
	if !errors.As(err, new(*json.SyntaxError)) {
		t.Errorf("Call = %v, want the JSON syntax error kept as its cause", err)
	}
	if sent {
		t.Error("a request with arguments that are not JSON was sent")
	}
}

func TestTheRequestIsTheOneNewRequestBuildsFromTheURL(t *testing.T) {
	// The URL arrives parsed and is set on the request rather than parsed
	// again, so the request must still be the one NewRequestWithContext
	// builds from the URL's text: the same target and Host header, an empty
	// port trimmed from both, and a body whose length is known and which a
	// transport can send again, as http.Transport does when a reused
	// connection turns out closed before anything was written to it.

	// Arrange
	const raw = "http://kea.example:/control?socket=dhcp4"
	client := NewClient(Settings{URL: parsedURL(t, raw), Service: "dhcp4"}, nil)
	body, err := json.Marshal(requestBody{Command: "status-get", Service: []string{"dhcp4"}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want, err := http.NewRequestWithContext(t.Context(), http.MethodPost, raw, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequestWithContext: %v", err)
	}

	// Act
	req := requestFor(t, client, t.Context(), "status-get")

	// Assert
	if *req.URL != *want.URL || req.Host != want.Host {
		t.Errorf("request to %s with Host %q, want %s with Host %q", req.URL, req.Host, want.URL, want.Host)
	}
	if req.Proto != want.Proto || req.ProtoMajor != want.ProtoMajor || req.ProtoMinor != want.ProtoMinor {
		t.Errorf("protocol = %s, want %s", req.Proto, want.Proto)
	}
	if req.ContentLength != want.ContentLength || req.GetBody == nil {
		t.Fatalf("content length = %d with GetBody set %v, want %d and set", req.ContentLength, req.GetBody != nil, want.ContentLength)
	}
	replayed, err := req.GetBody()
	if err != nil {
		t.Fatalf("GetBody: %v", err)
	}
	if again, _ := io.ReadAll(replayed); !bytes.Equal(again, body) {
		t.Errorf("GetBody gives %s, want the body %s", again, body)
	}
}

func TestEveryRequestHasItsOwnURL(t *testing.T) {
	// A request's URL may be changed by whatever handles it, and the client's
	// settings must not change with it, or the next command would go wherever
	// the last one was sent.

	// Arrange
	client := NewClient(Settings{URL: keaExample, Service: "dhcp4"}, nil)
	req := requestFor(t, client, t.Context(), "status-get")

	// Act
	req.URL.Host = "elsewhere.example"

	// Assert
	if client.settings.URL.Host != keaExample.Host {
		t.Errorf("the client's URL host is %q after its request's changed, want %q", client.settings.URL.Host, keaExample.Host)
	}
}

func TestNewClientDropsCredentialsInTheURL(t *testing.T) {
	// url.Userinfo prints its password, so a client that kept credentials
	// in its URL would show them wherever it is printed; and the client
	// sends only the credentials it is configured with.

	// Arrange
	settings := Settings{URL: parsedURL(t, "http://admin:"+sentinel+"@kea.example/"), Service: "dhcp4"}
	var userinfo *url.Userinfo
	var sentAuth bool
	transport := keatest.StubTransport{Err: keatest.ErrNoKea, Observe: func(req *http.Request) {
		userinfo = req.URL.User
		_, _, sentAuth = req.BasicAuth()
	}}

	// Act
	client := NewClient(settings, transport)
	_, _ = client.Call(t.Context(), "status-get", nil)

	// Assert
	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		if printed := fmt.Sprintf(verb, client); leaks(printed) || strings.Contains(printed, "admin") {
			t.Errorf("Sprintf(%q, client) = %q, want no credential in it", verb, printed)
		}
	}
	if userinfo != nil || sentAuth {
		t.Errorf("request URL userinfo = %v, basic auth sent %v; want neither", userinfo, sentAuth)
	}
}

func TestRequestIsPostedAsJSONUnderTheCallersDeadline(t *testing.T) {
	// Kea's control socket takes a JSON POST, and the scrape's deadline is
	// the one that bounds each command: the request carries the caller's.

	// Arrange
	client := NewClient(Settings{URL: keaExample, Service: "dhcp4"}, nil)
	want := time.Now().Add(time.Minute)
	ctx, cancel := context.WithDeadline(t.Context(), want)
	defer cancel()

	// Act
	req := requestFor(t, client, ctx, "status-get")

	// Assert
	if req.Method != http.MethodPost || req.URL.String() != "http://kea.example/" {
		t.Errorf("request = %s %s, want POST to the configured URL", req.Method, req.URL)
	}
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if deadline, ok := req.Context().Deadline(); !ok || !deadline.Equal(want) {
		t.Errorf("request deadline = %v (set %v), want the caller's %v", deadline, ok, want)
	}
}

func TestCallersCancellationReachesTheRequest(t *testing.T) {
	// The request runs under the caller's context, so a caller that gives up
	// stops the request with it.

	// Arrange
	client := NewClient(Settings{URL: keaExample, Service: "dhcp4"}, nil)
	parent, cancelParent := context.WithCancel(t.Context())
	req := requestFor(t, client, parent, "status-get")

	// Act
	cancelParent()

	// Assert
	if req.Context().Err() == nil {
		t.Error("the request outlived its caller's cancellation")
	}
}

func TestACallEndsByTheClientsTimeoutWhateverItsContext(t *testing.T) {
	// A caller's context may carry no deadline, or a later one than a single
	// command should ever take; the client's own timeout still ends the call,
	// so a Kea that never answers cannot hold it open. The failure is not a
	// cancellation: a scrape counts a Kea too slow to answer, and leaves out
	// only a command its own caller cancelled.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		client := NewClient(Settings{URL: keaExample, Service: "dhcp4", Timeout: 3 * time.Second}, keatest.HungControlSocket())
		start := time.Now()

		// Act
		_, err := client.Call(context.Background(), "status-get", nil)

		// Assert
		if waited := time.Since(start); err == nil || waited != 3*time.Second {
			t.Errorf("Call = %v after %v, want an error when the client's 3s passed", err, waited)
		}
		if errors.Is(err, context.Canceled) {
			t.Errorf("Call = %v, want a timeout, not a cancellation", err)
		}
	})
}

func TestACallItsCallerCancelsFailsAsCancelled(t *testing.T) {
	// A scrape leaves out of Kea's failure count a command it cancelled
	// itself, which it can tell only if the cancellation reaches it as one.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		client := NewClient(Settings{URL: keaExample, Service: "dhcp4", Timeout: time.Minute}, keatest.HungControlSocket())
		ctx, cancel := context.WithCancel(t.Context())
		failed := make(chan error, 1)
		go func() {
			_, err := client.Call(ctx, "status-get", nil)
			failed <- err
		}()
		synctest.Wait()

		// Act
		cancel()

		// Assert
		if err := <-failed; !errors.Is(err, context.Canceled) {
			t.Errorf("Call = %v, want the caller's cancellation", err)
		}
	})
}

func TestTransportFailureNamesTheCommand(t *testing.T) {
	// A refused connection or a timeout never reaches decodeReply, so
	// Call itself must say which command failed and why; it is all the log
	// shows for a Kea that is down. It says so without the URL, which may
	// hold credentials or, mistyped, a password in its path.

	// Arrange
	refused := errors.New("connection refused")
	client := NewClient(Settings{URL: parsedURL(t, "http://kea.example/"+sentinel)}, keatest.StubTransport{Err: refused})
	const want = `kea call "status-get": POST to the control socket: connection refused`

	// Act
	_, err := client.Call(t.Context(), "status-get", nil)

	// Assert
	if !errors.Is(err, refused) {
		t.Errorf("Call error = %v, want it to wrap the transport's error", err)
	}
	if err == nil || err.Error() != want {
		t.Errorf("Call error = %v, want %q", err, want)
	}
}

func TestCallDrainsAndClosesTheReply(t *testing.T) {
	// The JSON decoder stops after the first value, and a body left unread or
	// unclosed keeps its connection out of the pool, so every scrape would
	// open a new one to Kea's control socket.

	// Arrange: more trailing bytes than the decoder's first read takes, and
	// no more than drainLimit, so only the drain can consume them.
	body := newTrackedBody(`[{"result":0,"arguments":{}}]` + strings.Repeat(" ", drainLimit))
	client := NewClient(Settings{URL: keaExample}, keatest.StubTransport{Status: http.StatusOK, Body: body})

	// Act
	_, err := client.Call(t.Context(), "status-get", nil)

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

func TestKeasOwnRefusalsAreReportedByTheirFixedDescriptions(t *testing.T) {
	// Kea 3.2.1 answers a wrong password and an unsupported command with
	// these replies; Call reports each by its fixed description, and reads
	// the refused reply away so its connection can be reused.
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"a wrong password", http.StatusUnauthorized, `{ "result": 401, "text": "Unauthorized" }`, `kea call "status-get": HTTP 401 (Unauthorized)`},
		{
			"an unsupported command", http.StatusOK, `[ { "result": 2, "text": "'status-get' command not supported." } ]`,
			`kea "status-get" returned result=2 (command unsupported)`,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			body := newTrackedBody(testCase.body)
			client := NewClient(Settings{URL: keaExample}, keatest.StubTransport{Status: testCase.status, Body: body})

			// Act
			_, err := client.Call(t.Context(), "status-get", nil)

			// Assert
			if err == nil || err.Error() != testCase.want {
				t.Errorf("Call error = %v, want %q", err, testCase.want)
			}
			if !body.closed || body.unreadAtClose != 0 {
				t.Errorf("reply closed %v with %d bytes unread, want it read away and closed", body.closed, body.unreadAtClose)
			}
		})
	}
}

func TestARedirectIsReportedAndNotFollowed(t *testing.T) {
	// The credentials and the command are for the control socket configured,
	// and nothing it answers may send either anywhere else. http.Client on its
	// own follows each of these.
	tests := []struct {
		name     string
		status   int
		location string
		want     string
	}{
		{"from https to http", http.StatusMovedPermanently, "http://kea.example/", `kea call "status-get": HTTP 301 (Moved Permanently)`},
		{"to another port", http.StatusFound, "https://kea.example:8443/", `kea call "status-get": HTTP 302 (Found)`},
		{"to a subdomain", http.StatusSeeOther, "https://sub.kea.example/", `kea call "status-get": HTTP 303 (See Other)`},
		{"to another host", http.StatusTemporaryRedirect, "https://elsewhere.example/", `kea call "status-get": HTTP 307 (Temporary Redirect)`},
		{"to another path", http.StatusPermanentRedirect, "/elsewhere", `kea call "status-get": HTTP 308 (Permanent Redirect)`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			var sent []string
			client := NewClient(Settings{URL: parsedURL(t, "https://kea.example/"), User: "kea", Password: NewPassword("kea-password")}, keatest.StubTransport{
				Status:   testCase.status,
				Location: testCase.location,
				Body:     http.NoBody,
				Observe:  func(req *http.Request) { sent = append(sent, req.URL.String()) },
			})

			// Act
			_, err := client.Call(t.Context(), "status-get", nil)

			// Assert
			if err == nil || err.Error() != testCase.want {
				t.Errorf("Call failed with %v, want %s", err, testCase.want)
			}
			if want := []string{"https://kea.example/"}; !slices.Equal(sent, want) {
				t.Errorf("requests went to %q, want %q alone", sent, want)
			}
		})
	}
}

func TestNewClientCarriesItsSettingsAndTransport(t *testing.T) {
	// The settings and the transport must reach the client unchanged.

	// Arrange
	settings := Settings{
		URL:      parsedURL(t, "http://kea.example:8001/"),
		User:     "exporter",
		Password: NewPassword("kea-password"),
		Service:  "dhcp4",
		Timeout:  3 * time.Second,
	}
	transport := &keatest.StubTransport{Status: http.StatusOK}

	// Act
	client := NewClient(settings, transport)

	// Assert
	if client.httpClient == nil || client.httpClient.Transport != transport || client.httpClient.Timeout != settings.Timeout {
		t.Fatalf("HTTP client = %+v, want one using the transport and timeout passed in", client.httpClient)
	}
	if client.settings != settings {
		t.Errorf("settings = %+v, want %+v carried unchanged", client.settings, settings)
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
			settings := Settings{URL: keaExample, User: testCase.user, Password: NewPassword(testCase.password)}
			client := NewClient(settings, nil)

			// Act
			req := requestFor(t, client, t.Context(), "status-get")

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
