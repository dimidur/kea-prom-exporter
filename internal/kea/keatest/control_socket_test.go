package keatest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Tests for control_socket.go: the control socket that answers each command
// with its captured reply.

// commandRequest is a POST of command to the control socket under ctx, with
// the body a Kea client sends.
func commandRequest(t *testing.T, ctx context.Context, command string) *http.Request {
	t.Helper()
	body := `{"command": "` + command + `", "service": ["dhcp4"]}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://kea.test/", strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	return req
}

// replyBody is what resp's body holds, failing the test if it cannot be read.
func replyBody(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read the reply: %v", err)
	}
	return body
}

func TestAHealthyControlSocketAnswersEachCommandWithItsCapture(t *testing.T) {
	// A test of the whole exporter gets, for each command a scrape sends,
	// the reply the captured healthy Kea sent, envelope and all.
	for command, capture := range HealthyCaptures() {
		t.Run(command, func(t *testing.T) {
			// Arrange
			socket := HealthyControlSocket(t)

			// Act
			resp, err := socket.RoundTrip(commandRequest(t, t.Context(), command))

			// Assert
			if err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("RoundTrip = %+v, %v, want 200", resp, err)
			}
			if body := replyBody(t, resp); !bytes.Equal(body, Reply(t, capture)) {
				t.Errorf("reply = %s, want the capture %s", body, capture)
			}
		})
	}
}

func TestAControlSocketAnswersAnUnknownCommandAsKeaDoes(t *testing.T) {
	// Kea 3.2.1 answers a command it does not support with result 2, the
	// failure a scraper sees when a hook is not loaded.

	// Arrange
	socket := ControlSocket{}

	// Act
	resp, err := socket.RoundTrip(commandRequest(t, t.Context(), "subnet4-list"))

	// Assert
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	want := `[ { "result": 2, "text": "'subnet4-list' command not supported." } ]`
	if body := string(replyBody(t, resp)); body != want {
		t.Errorf("reply = %s, want %s", body, want)
	}
}

func TestAControlSocketShowsEachRequestToObserveAndFailsOneDoneByThen(t *testing.T) {
	// A test that holds a request, or lets it hang until its context is
	// done, sees it first, and a request done by then fails as a real
	// transport fails it.

	// Arrange
	ctx, cancel := context.WithCancel(t.Context())
	var observed *http.Request
	socket := ControlSocket{Observe: func(req *http.Request) {
		observed = req
		cancel()
	}}
	req := commandRequest(t, ctx, "status-get")

	// Act
	_, err := socket.RoundTrip(req)

	// Assert
	if observed != req {
		t.Error("Observe did not see the request")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("RoundTrip = %v, want the request context's error", err)
	}
}

func TestAHungControlSocketAnswersOnlyWhenTheRequestsContextIsDone(t *testing.T) {
	// Tests of a hung Kea rely on the socket holding a request exactly until
	// its context is done, and failing it then the way a real transport does.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		start := time.Now()

		// Act
		resp, err := HungControlSocket().RoundTrip(commandRequest(t, ctx, "status-get"))

		// Assert
		if waited := time.Since(start); waited != time.Minute || resp != nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("RoundTrip = %+v, %v after %v, want no answer and the context's error after its minute", resp, err, waited)
		}
	})
}

func TestAControlSocketFailsARequestItCannotRead(t *testing.T) {
	// A request that is not a control command is the test's own mistake, so
	// it fails rather than being answered as some command.

	// Arrange
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://kea.test/", strings.NewReader("not json"))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}

	// Act
	_, err = ControlSocket{}.RoundTrip(req)

	// Assert
	if err == nil {
		t.Error("RoundTrip answered a request that is not a control command")
	}
}
