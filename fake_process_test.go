package main

import (
	"fmt"
	"io/fs"
	"runtime/debug"
)

// What the process takes from outside, served from values a test chooses:
// its environment, its files and its build.

// envOf is a lookupEnv that serves variables from a map.
func envOf(vars map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := vars[name]
		return value, ok
	}
}

// filesOf is a readFile that serves files from a map, and reports any other
// name as not existing.
func filesOf(files map[string]string) func(string) ([]byte, error) {
	return func(name string) ([]byte, error) {
		contents, ok := files[name]
		if !ok {
			return nil, fmt.Errorf("open %s: %w", name, fs.ErrNotExist)
		}
		return []byte(contents), nil
	}
}

// sentinelBuildInfo is build info Go could have stamped into the binary.
func sentinelBuildInfo() (*debug.BuildInfo, bool) {
	return &debug.BuildInfo{
		GoVersion: "go0.0.0-sentinel",
		Settings:  []debug.BuildSetting{{Key: "vcs.revision", Value: "abc123"}},
	}, true
}

// testBuild is the build identity for tests that do not look at it.
var testBuild = buildID{version: "test", revision: "test", goVersion: "go-test"}
