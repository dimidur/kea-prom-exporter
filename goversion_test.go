package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

// Tests that the suite runs on the one Go version this module uses, and that
// the tools module uses it too.

// goLine returns the version a go.mod file's `go` line names.
func goLine(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	for line := range strings.Lines(string(data)) {
		if fields := strings.Fields(line); len(fields) >= 2 && fields[0] == "go" {
			return fields[1]
		}
	}
	t.Fatalf("%s has no go line", path)
	return ""
}

func TestGoVersionMatchesGoMod(t *testing.T) {
	// go.mod's `go` line is a floor to the go command: an older local Go
	// switches up to it, but a newer one runs as itself. CI and the image use
	// exactly the line, so a pass on any other Go proves nothing about them.

	// Arrange
	want := "go" + goLine(t, "go.mod")

	// Act: the version alone, without the X:<experiment> that a non-default
	// GOEXPERIMENT appends.
	got := strings.Fields(runtime.Version())[0]

	// Assert
	if got != want {
		t.Fatalf("running on %s but go.mod pins %s; rerun with GOTOOLCHAIN=%s", got, want, want)
	}
}

func TestToolsGoLineMatchesGoMod(t *testing.T) {
	// CI builds the commit-msg hook's commitlint from tools/go.mod with the Go
	// that go.mod names, and setup-go forbids a toolchain download, so a
	// higher line there would fail the build; a lower one would let the two
	// drift. go.mod stays the one place the Go version is chosen.

	// Arrange
	want := goLine(t, "go.mod")

	// Act
	got := goLine(t, "tools/go.mod")

	// Assert
	if got != want {
		t.Fatalf("tools/go.mod's go line is %s but go.mod's is %s; make them the same", got, want)
	}
}
