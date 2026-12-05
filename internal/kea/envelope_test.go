package kea

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// Tests for envelope.go: what counts as Kea's reply, and as a failed command.

func TestHTTPErrorBodyIsReportedAndBounded(t *testing.T) {
	// Kea explains 401/403 in the body. "HTTP 401" alone is the least useful
	// possible message for the most common misconfiguration, but an
	// unbounded body would let a proxy's HTML error page into the logs.

	// Arrange
	long := strings.Repeat("x", errBodyLimit*4)

	// Act
	_, err := interpretResponse("status-get", http.StatusUnauthorized, strings.NewReader(long))

	// Assert
	if err == nil {
		t.Fatal("a 401 was accepted")
	}
	if !strings.Contains(err.Error(), "HTTP 401") || !strings.Contains(err.Error(), "status-get") {
		t.Errorf("error does not name the status and the command: %v", err)
	}
	if !strings.Contains(err.Error(), "xxxx") {
		t.Errorf("error does not quote the response body: %v", err)
	}
	if count := strings.Count(err.Error(), "x"); count > errBodyLimit {
		t.Errorf("error quotes %d body bytes, want at most %d", count, errBodyLimit)
	}
}

func TestUnreadableReplyIsAnErrorThatSaysWhy(t *testing.T) {
	// A reply with nothing usable in it is a failure, and its error must still
	// say which command and what was wrong, since it is all the log will show.
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"error status with an empty body", http.StatusBadGateway, "", "HTTP 502"},
		{"success status with a body that is not JSON", http.StatusOK, "<html>", "decode response"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			body := strings.NewReader(testCase.body)

			// Act
			_, err := interpretResponse("status-get", testCase.status, body)

			// Assert
			if err == nil {
				t.Fatal("the reply was accepted")
			}
			if !strings.Contains(err.Error(), testCase.want) || !strings.Contains(err.Error(), "status-get") {
				t.Errorf("error = %v, want it to name status-get and contain %q", err, testCase.want)
			}
		})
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
			_, err := interpretResponse("status-get", testCase.status, reply)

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

func TestKeaResultErrorIsSurfaced(t *testing.T) {
	// A non-zero `result` is HTTP 200 with a failure inside, and must fail the
	// scrape with Kea's own explanation rather than be decoded as data.
	tests := []struct {
		name   string
		result int
		text   string
	}{
		{"error", 1, "unable to forward command"},
		{"unsupported command", 2, "'status-get' command not supported"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			reply := fmt.Sprintf(`[{"result":%d,"text":%q}]`, testCase.result, testCase.text)

			// Act
			_, err := interpretResponse("status-get", http.StatusOK, strings.NewReader(reply))

			// Assert
			if err == nil {
				t.Fatalf("result=%d was accepted", testCase.result)
			}
			if !strings.Contains(err.Error(), fmt.Sprintf("result=%d", testCase.result)) || !strings.Contains(err.Error(), testCase.text) {
				t.Errorf("error drops Kea's own explanation: %v", err)
			}
		})
	}
}

func TestEmptyResponseArrayIsAnError(t *testing.T) {
	// Kea wraps every response in an array with one entry per service the
	// command reached. A zero-length list therefore carries no result at all
	// and must not be read as "succeeded with nothing to report".

	// Arrange
	const reply = `[]`

	// Act
	_, err := interpretResponse("status-get", http.StatusOK, strings.NewReader(reply))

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
	const reply = `[{"result":0,"text":"first"},{"result":1,"text":"second"}]`

	// Act
	got, err := interpretResponse("status-get", http.StatusOK, strings.NewReader(reply))

	// Assert
	if err != nil {
		t.Fatalf("interpretResponse: %v, want the first entry's success", err)
	}
	if got.Text != "first" {
		t.Errorf("reply text = %q, want the first entry's", got.Text)
	}
}
