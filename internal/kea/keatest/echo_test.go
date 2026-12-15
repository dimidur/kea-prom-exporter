package keatest

import (
	"encoding/base64"
	"io"
	"net/http"
	"testing"
)

// Tests for echo.go: an upstream that echoes credentials, and the check that
// a text gives none away.

// echoedPassword is the password the echo tests send.
const echoedPassword = "SENTINEL-hunter2"

// echoedToken is the basic auth token for exporter and echoedPassword.
var echoedToken = base64.StdEncoding.EncodeToString([]byte("exporter:" + echoedPassword))

func TestEveryEchoCarriesTheCredential(t *testing.T) {
	// A test that an error gives no credential away proves nothing unless
	// the echo really carries it, so each form must hold the header, and
	// HoldsCredential must find it there.
	wantInBody := map[Echo]string{
		echoPlain:   "Authorization: Basic " + echoedToken + "\r\n",
		echoKeaText: `[{"result":1,"text":"Authorization: Basic ` + echoedToken + `\r\n"}]`,
	}
	for _, echo := range Echoes() {
		t.Run(echo.String(), func(t *testing.T) {
			// Arrange
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://kea.test/", nil)
			req.SetBasicAuth("exporter", echoedPassword)

			// Act
			resp, err := EchoingTransport{Status: http.StatusUnauthorized, Echo: echo}.RoundTrip(req)

			// Assert
			if err != nil || resp.StatusCode != http.StatusUnauthorized || resp.Request != req {
				t.Fatalf("RoundTrip = %+v, %v, want status 401", resp, err)
			}
			body, _ := io.ReadAll(resp.Body)
			if string(body) != wantInBody[echo] {
				t.Errorf("body = %q, want %q", body, wantInBody[echo])
			}
			if !HoldsCredential(string(body), "exporter", echoedPassword) {
				t.Errorf("HoldsCredential missed the credential in %q", body)
			}
		})
	}
}

func TestEveryEchoHasAName(t *testing.T) {
	// A subtest is named by its echo, so a form added without a name would
	// run unnamed, and two of them would share a name.

	// Arrange
	seen := map[string]bool{}

	// Act
	for _, echo := range Echoes() {
		seen[echo.String()] = true
	}

	// Assert
	if seen[""] || len(seen) != len(Echoes()) {
		t.Errorf("echo names = %v, want one non-empty name for each of %d forms", seen, len(Echoes()))
	}
}

func TestHoldsCredentialFindsAPieceOrThePasswordAndNothingElse(t *testing.T) {
	// Part of a token gives part of the password away, so eight characters
	// of it are enough to count, and text without any is clean.
	cases := []struct {
		name string
		text string
		want bool
	}{
		{"the password", "said " + echoedPassword, true},
		{"eight characters of the token", "ends in " + echoedToken[len(echoedToken)-8:], true},
		{"seven characters of the token", "ends in " + echoedToken[len(echoedToken)-7:], false},
		{"nothing of either", "HTTP 401 (Unauthorized)", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			text := testCase.text

			// Act
			got := HoldsCredential(text, "exporter", echoedPassword)

			// Assert
			if got != testCase.want {
				t.Errorf("HoldsCredential(%q) = %v, want %v", text, got, testCase.want)
			}
		})
	}
}
