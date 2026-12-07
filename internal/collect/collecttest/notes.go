package collecttest

// A noter that records the keys noted.
//
// One reason to change: what is recorded of a key noted.

// Notes is a noter that records each key noted, in order.
type Notes []string

// Note records key.
func (n *Notes) Note(key string) { *n = append(*n, key) }
