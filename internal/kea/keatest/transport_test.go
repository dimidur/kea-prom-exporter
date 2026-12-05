package keatest

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Tests for transport.go: the transport that answers in place of the
// network.

func TestStubTransportAnswersWithItsStatusAndBody(t *testing.T) {
	// A test that wants Kea's answer gets exactly the status and body it set,
	// and sees the request on its way out.

	// Arrange
	var observed *http.Request
	body := io.NopCloser(strings.NewReader("reply"))
	transport := StubTransport{Status: http.StatusAccepted, Body: body, Observe: func(req *http.Request) { observed = req }}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://kea.test/", nil)

	// Act
	resp, err := transport.RoundTrip(req)

	// Assert
	if err != nil || resp.StatusCode != http.StatusAccepted || resp.Body != body || resp.Request != req {
		t.Errorf("RoundTrip = %+v, %v, want status 202 with the body set", resp, err)
	}
	if observed != req {
		t.Error("Observe did not see the request")
	}
}

func TestStubTransportFailsLikeTheNetwork(t *testing.T) {
	// A failure is either the one the test set, or the request context's
	// once it is done, as a real transport fails; the context comes first.
	failure := errors.New("refused")
	done, cancel := context.WithCancel(t.Context())
	cancel()
	tests := []struct {
		name string
		ctx  context.Context
		err  error
		want error
	}{
		{"the error set", t.Context(), failure, failure},
		{"a done request", done, failure, context.Canceled},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			transport := StubTransport{Err: testCase.err}
			req, _ := http.NewRequestWithContext(testCase.ctx, http.MethodPost, "http://kea.test/", nil)

			// Act
			_, err := transport.RoundTrip(req)

			// Assert
			if !errors.Is(err, testCase.want) {
				t.Errorf("RoundTrip error = %v, want %v", err, testCase.want)
			}
		})
	}
}
