package kea

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
)

// Tests for envelope.go: what counts as Kea's reply, and as a failed command.

func TestAnErrorStatusIsReportedByItsFixedDescription(t *testing.T) {
	// "HTTP 401" alone says little about the most common misconfiguration,
	// so the status comes with its fixed description. The body is never
	// quoted, even Kea's own: a peer that is not Kea may echo the request
	// back, credentials and all, and Kea's own text adds nothing the status
	// does not say.
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		// Kea 3.2.1's own answer to a wrong password.
		{"Kea's refused credential", http.StatusUnauthorized, `{ "result": 401, "text": "Unauthorized" }`, `kea call "status-get": HTTP 401 (Unauthorized)`},
		{"an echoed request", http.StatusForbidden, "Authorization: Basic abc\r\n", `kea call "status-get": HTTP 403 (Forbidden)`},
		{"a status with no description", 599, "Authorization: Basic abc\r\n", `kea call "status-get": HTTP 599`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			body := strings.NewReader(testCase.body)

			// Act
			_, err := decodeReply("status-get", testCase.status, body)

			// Assert
			if err == nil || err.Error() != testCase.want {
				t.Errorf("error = %v, want %q", err, testCase.want)
			}
		})
	}
}

func TestAReplyThatDoesNotDecodeIsReportedByItsKind(t *testing.T) {
	// json's errors quote the reply, which may hold whatever the peer echoed,
	// so a reply that does not decode is described by the kind of failure
	// alone, found by the error's type.
	cases := []struct {
		name string
		body string
		want string
	}{
		{"no body", "", `kea call "status-get": empty reply`},
		{"not JSON", "Authorization: Basic abc", `kea call "status-get": reply is not valid JSON`},
		{"cut short", `[{"result":0`, `kea call "status-get": reply is not valid JSON`},
		{"not a list", `{"headers": {"Authorization": "Basic abc"}}`, `kea call "status-get": reply is not a list of results`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			body := strings.NewReader(testCase.body)

			// Act
			_, err := decodeReply("status-get", http.StatusOK, body)

			// Assert
			if err == nil || err.Error() != testCase.want {
				t.Errorf("error = %v, want %q", err, testCase.want)
			}
		})
	}
}

func TestAReplyThatCannotBeReadIsReportedByTheReadsError(t *testing.T) {
	// A read cut short, whether at once or part way through the reply, is
	// not Kea sending bad JSON: the read's own error comes back, so a
	// scrape tells a cancellation, which it does not count against Kea,
	// from a deadline that passed, which it does.
	readErrs := []error{context.Canceled, context.DeadlineExceeded}
	bodies := map[string]func(error) io.Reader{
		"at once": iotest.ErrReader,
		"part way": func(err error) io.Reader {
			return io.MultiReader(strings.NewReader(`[{"result":`), iotest.ErrReader(err))
		},
	}
	for name, body := range bodies {
		for _, readErr := range readErrs {
			t.Run(name+", "+readErr.Error(), func(t *testing.T) {
				// Arrange
				reply := body(readErr)

				// Act
				_, err := decodeReply("status-get", http.StatusOK, reply)

				// Assert
				if !errors.Is(err, readErr) {
					t.Errorf("error = %v, want the read's %v", err, readErr)
				}
			})
		}
	}
}

func TestOnlyA2xxStatusIsReadAsKeasReply(t *testing.T) {
	// Kea itself answers 200, but a reverse proxy in front of the control
	// socket may answer 204/206 or similar, and rejecting those would turn a
	// working deployment into kea_up 0. Outside 2xx the body is not Kea's: a
	// 1xx is not a final answer, and a 3xx from an auth proxy is a login page
	// that would otherwise be decoded as statistics. Every case sends a body
	// that parses, so only the status decides.
	tests := []struct {
		status int
		accept bool
	}{
		{http.StatusContinue, false},
		{199, false},
		{http.StatusOK, true},
		{http.StatusAccepted, true},
		{299, true},
		{http.StatusMultipleChoices, false},
		{http.StatusFound, false},
	}
	for _, testCase := range tests {
		t.Run(strconv.Itoa(testCase.status), func(t *testing.T) {
			// Arrange
			reply := strings.NewReader(`[{"result":0,"arguments":{}}]`)

			// Act
			_, err := decodeReply("status-get", testCase.status, reply)

			// Assert
			switch {
			case testCase.accept && err != nil:
				t.Errorf("HTTP %d refused: %v", testCase.status, err)
			case !testCase.accept && err == nil:
				t.Errorf("HTTP %d was read as Kea's reply", testCase.status)
			case !testCase.accept && !strings.Contains(err.Error(), strconv.Itoa(testCase.status)):
				t.Errorf("error %q does not name the status code", err)
			}
		})
	}
}

func TestAFailedResultIsReportedByItsCode(t *testing.T) {
	// A non-zero result is HTTP 200 with a failure inside, and must fail the
	// scrape rather than be decoded as data, empty included. The error names
	// the code as Kea defines it and never quotes the text beside it, which
	// a peer that is not Kea may fill with the echoed request.
	tests := []struct {
		result int
		want   string
	}{
		{1, `kea "status-get" returned result=1 (error)`},
		{2, `kea "status-get" returned result=2 (command unsupported)`},
		{3, `kea "status-get" returned result=3 (empty)`},
		{4, `kea "status-get" returned result=4 (conflict)`},
		{5, `kea "status-get" returned result=5 (fatal error)`},
		{6, `kea "status-get" returned result=6 (not a code Kea defines)`},
		{-1, `kea "status-get" returned result=-1 (not a code Kea defines)`},
	}
	for _, testCase := range tests {
		t.Run(strconv.Itoa(testCase.result), func(t *testing.T) {
			// Arrange
			reply := `[{"result":` + strconv.Itoa(testCase.result) + `,"text":"Authorization: Basic abc"}]`

			// Act
			_, err := decodeReply("status-get", http.StatusOK, strings.NewReader(reply))

			// Assert
			if err == nil || err.Error() != testCase.want {
				t.Errorf("error = %v, want %q", err, testCase.want)
			}
		})
	}
}

func TestEveryResultCodeKeaDefinesHasADescription(t *testing.T) {
	// A failed result is reported by its description alone, so a code added
	// without one would be reported as "".

	// Arrange
	seen := map[string]bool{}

	// Act
	for code := range resultCodeCount {
		seen[code.String()] = true
	}

	// Assert
	if seen[""] || seen[resultCodeCount.String()] || len(seen) != int(resultCodeCount) {
		t.Errorf("descriptions = %v, want one of its own for each of the %d codes Kea defines", seen, resultCodeCount)
	}
}

func TestEmptyResponseArrayIsAnError(t *testing.T) {
	// Kea wraps every response in an array with one entry per service the
	// command reached. A zero-length list therefore carries no result at all
	// and must not be read as "succeeded with nothing to report".

	// Arrange
	const reply = `[]`

	// Act
	_, err := decodeReply("status-get", http.StatusOK, strings.NewReader(reply))

	// Assert
	if err == nil {
		t.Fatal("an empty response array was accepted")
	}
	if !strings.Contains(err.Error(), "empty response array") {
		t.Errorf("error does not explain the empty array: %v", err)
	}
}

func TestFirstResponseInTheArrayIsTheReply(t *testing.T) {
	// The exporter names one service, so the reply that answers it is the
	// first entry; any entry after it must not decide the outcome.

	// Arrange
	const reply = `[{"result":0,"arguments":{"entry":"first"}},{"result":1,"arguments":{"entry":"second"}}]`

	// Act
	got, err := decodeReply("status-get", http.StatusOK, strings.NewReader(reply))

	// Assert
	if err != nil {
		t.Fatalf("decodeReply: %v, want the first entry's success", err)
	}
	if want := []byte(`{"entry":"first"}`); !bytes.Equal(got.Arguments, want) {
		t.Errorf("reply arguments = %s, want the first entry's %s", got.Arguments, want)
	}
}
