package collect

// A noter that keeps what it is told to note.

// keyRecorder is a noter that records each key noted, in order.
type keyRecorder []string

// Note records key.
func (r *keyRecorder) Note(key string) { *r = append(*r, key) }
