package collecttest

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// Tests for hanging_kea.go: the Kea that never answers.

func TestAHangingKeaAnswersOnlyWhenItsCallsContextIsDone(t *testing.T) {
	// Tests of a hung Kea rely on the fake holding a call exactly until its
	// context is done, and failing it then the way a real client does.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		start := time.Now()

		// Act
		reply, err := HangingKea{}.Call(ctx, "status-get", nil)

		// Assert
		if waited := time.Since(start); waited != time.Minute || reply != nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Call = %s, %v after %v, want no reply and the context's error after its minute", reply, err, waited)
		}
	})
}
