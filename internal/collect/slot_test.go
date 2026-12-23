package collect

import "testing"

// Tests for slot.go: room for one holder at a time.

func TestOneHolderAtATimeHoldsTheSlot(t *testing.T) {
	// The slot can be held by one at a time, and again once released: a
	// second holder is turned away rather than kept waiting, and a slot
	// never released would turn every later holder away.

	// Arrange
	shared := newSlot()
	first := shared.tryHold()

	// Act
	second := shared.tryHold()
	shared.release()
	afterRelease := shared.tryHold()

	// Assert
	if !first || second || !afterRelease {
		t.Errorf("tryHold = %v, then %v while held, then %v after release; want true, false, true", first, second, afterRelease)
	}
}
