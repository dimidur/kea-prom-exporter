package collect

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// Tests for colon_hex.go: octets as Kea writes them in a lease.

func TestColonHexKeepsTheTextAndTheOctetsItSpells(t *testing.T) {
	// The label is the text as Kea wrote it, and the hash takes the octets,
	// so both are kept; empty text is no octets, as Kea writes a lease with
	// none.
	tests := []struct {
		name string
		text string
		want []byte
	}{
		{"a MAC", "02:00:00:00:00:10", []byte{0x02, 0, 0, 0, 0, 0x10}},
		{"a client identifier", "01:02:00:00:00:00:10", []byte{0x01, 0x02, 0, 0, 0, 0, 0x10}},
		{"one octet, its digits letters", "ff", []byte{0xff}},
		{"nothing", "", nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			var read colonHex

			// Act
			err := read.UnmarshalText([]byte(testCase.text))

			// Assert
			if err != nil || read.text != testCase.text || !bytes.Equal(read.octets, testCase.want) {
				t.Errorf("UnmarshalText(%q) = %q % x, %v; want % x", testCase.text, read.text, read.octets, err, testCase.want)
			}
		})
	}
}

func TestTextThatIsNotColonHexIsRefusedWithoutQuotingIt(t *testing.T) {
	// Kea writes each octet as two hex digits and separates them with
	// colons; any other text would hash to octets Kea did not hash, so it is
	// refused, the octets read before are kept, and the refusal does not
	// quote the text.
	tests := []struct {
		name string
		text string
	}{
		{"an octet of one digit", "2:00"},
		{"an octet of three digits", "002:00"},
		{"no separator", "0200"},
		{"another separator", "02-00"},
		{"an empty octet", "02::00"},
		{"a separator at the end", "02:"},
		{"a digit that is not hex", "0g"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			read := colonHex{text: "aa", octets: []byte{0xaa}}

			// Act
			err := read.UnmarshalText([]byte(testCase.text))

			// Assert
			if !errors.Is(err, errNotColonHex) || strings.Contains(err.Error(), testCase.text) ||
				read.text != "aa" || !bytes.Equal(read.octets, []byte{0xaa}) {
				t.Errorf("UnmarshalText(%q) = %v, leaving %q % x; want errNotColonHex, not quoting it, aa kept",
					testCase.text, err, read.text, read.octets)
			}
		})
	}
}
