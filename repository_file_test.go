package main

import (
	"os"
	"testing"
)

// Reading the repository's own files.

// readFile is the content of the repository file at path, relative to the
// module root; it fails t when the file cannot be read.
func readFile(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return content
}
