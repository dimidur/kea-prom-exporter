package keatest

import (
	"encoding/base64"
	"testing"
)

// Tests for credential.go: the check that a text gives no credential away.

// password is the password the tests look for.
const password = "SENTINEL-hunter2"

// token is the basic auth token for exporter and password.
var token = base64.StdEncoding.EncodeToString([]byte("exporter:" + password))

func TestHoldsCredentialFindsAPieceOrThePasswordAndNothingElse(t *testing.T) {
	// Part of a token gives part of the password away, so eight characters
	// of it are enough to count, and text without any is clean.
	cases := []struct {
		name string
		text string
		want bool
	}{
		{"the password", "said " + password, true},
		{"eight characters of the token", "ends in " + token[len(token)-8:], true},
		{"seven characters of the token", "ends in " + token[len(token)-7:], false},
		{"nothing of either", "HTTP 401 (Unauthorized)", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			text := testCase.text

			// Act
			got := HoldsCredential(text, "exporter", password)

			// Assert
			if got != testCase.want {
				t.Errorf("HoldsCredential(%q) = %v, want %v", text, got, testCase.want)
			}
		})
	}
}
