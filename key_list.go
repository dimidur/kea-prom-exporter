package main

// Reading a flag value that lists keys, separated by commas.
//
// One reason to change: what a key list flag accepts.

import "strings"

// keyList is a flag value of keys separated by commas. Each key is taken
// without the spaces around it, and an empty one is left out, so neither
// "a,,b" nor "a, b" names a key no one meant. A key cannot hold a comma.
type keyList []string

// Set holds the keys value lists, in the order listed, in place of those
// held before. It accepts every value.
func (l *keyList) Set(value string) error {
	var keys []string
	for key := range strings.SplitSeq(value, ",") {
		if key = strings.TrimSpace(key); key != "" {
			keys = append(keys, key)
		}
	}
	*l = keys
	return nil
}

// String is the keys held, separated by commas.
func (l *keyList) String() string {
	return strings.Join(*l, ",")
}
