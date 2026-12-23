package collect

// Room for one holder at a time, taken without waiting.
//
// One reason to change: how one caller at a time is let through.

// slot has room for one holder at a time: tryHold takes it without waiting,
// and release gives it back. Make one with newSlot; the zero value is not
// usable.
type slot struct {
	// held has room for one: the holder holds the slot.
	held chan struct{}
}

// newSlot returns a slot nobody holds.
func newSlot() slot {
	return slot{held: make(chan struct{}, 1)}
}

// tryHold takes the slot for the caller and reports whether it could: false
// while another holds it.
func (s slot) tryHold() bool {
	select {
	case s.held <- struct{}{}:
		return true
	default:
		return false
	}
}

// release gives the slot back after tryHold.
func (s slot) release() { <-s.held }
