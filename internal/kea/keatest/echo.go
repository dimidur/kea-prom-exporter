package keatest

// An upstream that echoes the credentials it was sent, and the check that a
// text gives none of them away.
//
// One reason to change: the forms in which an echo carries a credential.

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// Echo is a form in which an upstream writes back the request it received,
// Authorization header included.
type Echo int

const (
	// echoPlain is the request's headers as written on the wire.
	echoPlain Echo = iota
	// echoKeaText is a reply shaped like Kea's, a failed result whose text
	// is the plain headers.
	echoKeaText

	echoCount
)

// echoNames names each Echo; its length is the number of Echo forms.
var echoNames = [echoCount]string{"plain", "Kea's text"}

// Echoes returns every Echo form.
func Echoes() []Echo {
	echoes := make([]Echo, 0, echoCount)
	for echo := range echoCount {
		echoes = append(echoes, echo)
	}
	return echoes
}

// String names the form.
func (e Echo) String() string {
	return echoNames[e]
}

// body writes req back in the form.
func (e Echo) body(req *http.Request) string {
	var plain strings.Builder
	_ = req.Header.Write(&plain)
	if e != echoKeaText {
		return plain.String()
	}
	// Marshal cannot fail on a string.
	text, _ := json.Marshal(plain.String())
	return `[{"result":1,"text":` + string(text) + `}]`
}

// EchoingTransport stands in for an upstream that answers every request with
// Status and the request written back in the form Echo.
type EchoingTransport struct {
	Status int
	Echo   Echo
}

// RoundTrip answers req as described on EchoingTransport.
func (e EchoingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: e.Status,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(e.Echo.body(req))),
		Request:    req,
	}, nil
}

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
