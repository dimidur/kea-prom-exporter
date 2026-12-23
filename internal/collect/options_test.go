package collect

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// Tests for options.go: the lease exports by name.

func TestALeaseExportIsSetAndPrintedByItsName(t *testing.T) {
	// A flag sets the export by name and --help prints its default by name,
	// so each export's name reads back as the same export.
	for _, name := range LeaseExportNames() {
		t.Run(name, func(t *testing.T) {
			// Arrange
			var export LeaseExport

			// Act
			err := export.UnmarshalText([]byte(name))
			printed, printErr := export.MarshalText()

			// Assert
			if err != nil || printErr != nil || string(printed) != name {
				t.Errorf("UnmarshalText(%q) = %v, then printed %q, %v; want it read and printed back", name, err, printed, printErr)
			}
		})
	}
}

func TestTheZeroLeaseExportIsOffAndListedFirst(t *testing.T) {
	// Options left unset export no lease, and the names list the zero
	// value's first, as --help reads them.

	// Arrange
	var export LeaseExport

	// Act
	printed, err := export.MarshalText()
	names := LeaseExportNames()

	// Assert
	if err != nil || string(printed) != "off" || export != leaseExportOff || names[0] != "off" {
		t.Errorf("the zero export prints %q, %v, with names %v; want off, listed first", printed, err, names)
	}
}

func TestTheLeaseExportNamesAreACopy(t *testing.T) {
	// A caller that changes the names it was given changes no export's name.

	// Arrange
	names := LeaseExportNames()

	// Act
	names[0] = "changed"

	// Assert
	if again := LeaseExportNames(); !slices.Equal(again, []string{"off", "active", "all"}) {
		t.Errorf("names after a caller changed its copy = %v, want off, active and all", again)
	}
}

func TestAnUnknownLeaseExportIsRefusedWithoutQuotingIt(t *testing.T) {
	// A name no export has is refused, the export set is kept, and the
	// refusal does not quote the name, which may be a password set in the
	// wrong variable.

	// Arrange
	export := leaseExportAll
	const unknown = "secret-in-the-wrong-variable"

	// Act
	err := export.UnmarshalText([]byte(unknown))

	// Assert
	if !errors.Is(err, errUnknownLeaseExport) || strings.Contains(err.Error(), unknown) || export != leaseExportAll {
		t.Errorf("UnmarshalText = %v, export now %v; want errUnknownLeaseExport, not quoting the name, all kept", err, export)
	}
}

func TestAValueNoLeaseExportHasIsNotPrinted(t *testing.T) {
	// Printing a value outside the exports is refused rather than printed
	// as an empty name.
	tests := []struct {
		name  string
		value LeaseExport
	}{
		{"below the first", -1},
		{"past the last", LeaseExport(len(LeaseExportNames()))},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			export := testCase.value

			// Act
			printed, err := export.MarshalText()

			// Assert
			if !errors.Is(err, errNoSuchLeaseExport) || printed != nil {
				t.Errorf("MarshalText of %d = %q, %v; want errNoSuchLeaseExport", int(export), printed, err)
			}
		})
	}
}
