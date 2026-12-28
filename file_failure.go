package main

// Saying why a file could not be read, without saying where it is.
//
// One reason to change: what a failure to read a file reports.

import (
	"errors"
	"io/fs"
)

// withoutPath is the cause of err, a failure to read a file, without the
// file's path when err is an *fs.PathError, and err whole otherwise.
func withoutPath(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}
