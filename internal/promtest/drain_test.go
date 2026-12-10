package promtest

import "testing"

// Tests for drain.go: everything a producer sends, read while it sends.

func TestDrainRunsTheProducerOnTheCallersGoroutine(t *testing.T) {
	// A Collect or Describe under test may end its test, and a panic in it
	// names its test, only when it runs on that test's goroutine: ending the
	// test from another goroutine leaves the test running on.

	// Arrange
	continued := false

	// Act
	t.Run("a producer that ends its test", func(t *testing.T) {
		drain(func(out chan<- int) {
			out <- 1
			t.SkipNow()
		})
		continued = true
	})

	// Assert
	if continued {
		t.Error("the test went on after its producer ended it")
	}
}
