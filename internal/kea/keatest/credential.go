package keatest

// The check that a text gives no credential away.
//
// One reason to change: the forms in which a text gives a credential away.

import (
	"encoding/base64"
	"strings"
)

// pieceLength is the length of the shortest piece of a token that gives
// part of it away.
const pieceLength = 8

// HoldsCredential reports whether text gives away password, which is not
// empty, or the basic auth token that sends it for user: the password
// itself, or any pieceLength characters of the token.
func HoldsCredential(text, user, password string) bool {
	if strings.Contains(text, password) {
		return true
	}
	token := base64.StdEncoding.EncodeToString([]byte(user + ":" + password))
	for start := 0; start+pieceLength <= len(token); start++ {
		if strings.Contains(text, token[start:start+pieceLength]) {
			return true
		}
	}
	return false
}
