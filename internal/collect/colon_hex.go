package collect

// Octets as Kea writes them in a lease: two hex digits each, separated by
// colons.
//
// One reason to change: how Kea writes a lease's MAC or client identifier.

import (
	"encoding/hex"
	"errors"
	"strings"
)

// errNotColonHex refuses text that is not octets in colon-separated hex,
// without quoting it.
var errNotColonHex = errors.New("not octets of two hex digits separated by colons")

// colonHex is a string of octets as Kea writes a lease's MAC or client
// identifier, "01:0a:ff", kept as written and as the octets it spells. Its
// zero value is no octets, as Kea leaves a client identifier out.
type colonHex struct {
	text   string
	octets []byte
}

// UnmarshalText sets the octets to those text spells, and refuses text that
// does not spell octets as Kea writes them with errNotColonHex, leaving the
// octets as they were. Empty text is no octets.
func (c *colonHex) UnmarshalText(text []byte) error {
	var octets []byte
	if len(text) > 0 {
		for digits := range strings.SplitSeq(string(text), ":") {
			octet, err := hex.DecodeString(digits)
			if err != nil || len(octet) != 1 {
				return errNotColonHex
			}
			octets = append(octets, octet[0])
		}
	}
	*c = colonHex{text: string(text), octets: octets}
	return nil
}
