package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
)

// Tests for targets_file.go: which files list targets, and how a file that
// does not is reported.

func TestATargetsFileListsItsTargetsByName(t *testing.T) {
	// What the file says of each Kea is what the exporter connects with, and
	// a password file's path is held as a secret from the moment it is read.

	// Arrange
	contents := []byte(`# Both peers.
targets:
  kea1:
    url: https://kea1.test:8001/
    user: exporter
    password_file: /run/secrets/kea1
  kea-2.dhcp_b:
    url: http://kea2.test:8001/
`)

	// Act
	targets, err := parseTargets(contents)

	// Assert
	if err != nil {
		t.Fatalf("parseTargets: %v", err)
	}
	if names := slices.Sorted(maps.Keys(targets)); !slices.Equal(names, []targetName{"kea-2.dhcp_b", "kea1"}) {
		t.Fatalf("targets = %q, want kea-2.dhcp_b and kea1", names)
	}
	first, second := targets["kea1"], targets["kea-2.dhcp_b"]
	if first.URL.String() != "https://kea1.test:8001/" || first.User != "exporter" || first.PasswordFile.path() != "/run/secrets/kea1" {
		t.Errorf("kea1 = %s, user %q, password file read %v; want what the file says", first.URL.String(), first.User, !first.PasswordFile.IsZero())
	}
	if second.URL.String() != "http://kea2.test:8001/" || second.User != "" || !second.PasswordFile.IsZero() {
		t.Errorf("kea-2.dhcp_b = %s, user %q, a password file %v; want a URL alone", second.URL.String(), second.User, !second.PasswordFile.IsZero())
	}
}

func TestAFileThatListsNoUsableTargetsIsRefusedWithoutQuotingIt(t *testing.T) {
	// A file the exporter cannot take whole stops it, rather than leave a Kea
	// out in silence. The refusal gives the line where it is known, and never
	// quotes the file, since a password may be pasted anywhere in it: the
	// library's own errors quote what they refuse.
	tests := []struct {
		name     string
		contents string
		line     int // 0 when the refusal gives none
		want     error
	}{
		{"broken syntax", "targets:\n  kea1: {url: " + sentinelPassword + "\n", 3, errTargetsNotYAML},
		{"an anchor that is not there", "targets:\n  kea1: *" + sentinelPassword + "\n", 2, errTargetsNotYAML},
		{"bytes that are not text", "targets:\n  \xff\xfe\n", 0, errTargetsNotYAML},
		{"a key a target does not have", "targets:\n  kea1:\n    url: http://kea1.test/\n    " + sentinelPassword + ": x\n", 4, errTargetsShape},
		{"an inline password", "targets:\n  kea1:\n    url: http://kea1.test/\n    password: " + sentinelPassword + "\n", 4, errTargetsShape},
		{"a key the file does not have", sentinelPassword + ": {}\n", 1, errTargetsShape},
		{"a name given twice", "targets:\n  kea1:\n    url: http://a.test/\n  kea1:\n    url: http://b.test/\n", 4, errTargetsShape},
		{"a key given twice", "targets:\n  kea1:\n    url: http://a.test/\n    url: http://b.test/\n", 4, errTargetsShape},
		{"a target that is text", "targets:\n  kea1: " + sentinelPassword + "\n", 2, errTargetsShape},
		{"a list of targets", "targets:\n  - " + sentinelPassword + "\n", 2, errTargetsShape},
		{"a URL that is a mapping", "targets:\n  kea1:\n    url: {" + sentinelPassword + ": x}\n", 3, errTargetsShape},
		{"text alone", sentinelPassword + "\n", 1, errTargetsShape},
		{"a URL as a name", "targets:\n  http://admin:" + sentinelPassword + "@kea.test/:\n    url: http://kea1.test/\n", 2, errTargetName},
		{"a name that is null", "targets:\n  kea1:\n    url: http://a.test/\n  null:\n    url: http://b.test/\n", 4, errTargetName},
		{"a name that is null in short", "targets:\n  kea1:\n    url: http://a.test/\n  ~:\n    url: http://b.test/\n", 4, errTargetName},
		{"a name left out", "targets:\n  kea1:\n    url: http://a.test/\n  : {url: http://b.test/}\n", 4, errTargetName},
		{"a name given again as an alias", "targets:\n  &a kea1:\n    url: http://a.test/\n  *a :\n    url: http://b.test/\n", 4, errTargetName},
		{"a name given again in base64", "targets:\n  kea1a:\n    url: http://a.test/\n  !!binary a2VhMWEx:\n    url: http://b.test/\n", 4, errTargetName},
		{"a number that is a name given again", "targets:\n  \"1\":\n    url: http://a.test/\n  1:\n    url: http://b.test/\n", 4, errTargetsShape},
		{"a wrong name after another problem", "targets:\n  kea1:\n    typo: x\n  a/b:\n    url: http://kea1.test/\n", 4, errTargetName},
		{"two problems in entries", "targets:\n  kea1:\n    typo: x\n  kea2:\n    typo: x\n", 3, errTargetsShape},
		{"a second document", "targets:\n  kea1:\n    url: http://a.test/\n---\ntargets:\n  kea2:\n    url: http://b.test/\n", 0, errTargetsSeveralDocuments},
		{"a broken second document", "targets:\n  kea1:\n    url: http://a.test/\n---\n{" + sentinelPassword + "\n", 6, errTargetsNotYAML},
		{"an empty file", "", 0, errNoTargets},
		{"comments alone", "# targets:\n", 0, errNoTargets},
		{"no targets under the key", "targets:\n", 0, errNoTargets},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			contents := []byte(testCase.contents)
			want := testCase.want.Error()
			if testCase.line != 0 {
				want = fmt.Sprintf("line %d: %s", testCase.line, want)
			}

			// Act
			_, err := parseTargets(contents)

			// Assert
			if !errors.Is(err, testCase.want) || err.Error() != want {
				t.Errorf("parseTargets failed with %v, want %s", err, want)
			}
		})
	}
}
