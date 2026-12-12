package promtest

// Draining what a producer sends on a channel.
//
// One reason to change: how a producer's channel is read.

// drain runs send on the caller's goroutine with a reader draining the
// channel concurrently, and returns everything sent, in order, once send has
// returned. send stays on the caller's goroutine, so a panic in it is
// reported against the test that called it, and it may end that test; the
// reader then finishes rather than waiting on the channel for good.
func drain[Value any](send func(chan<- Value)) []Value {
	sent := make(chan Value)
	done := make(chan []Value, 1)
	go func() {
		var all []Value
		for value := range sent {
			all = append(all, value)
		}
		done <- all
	}()
	func() {
		defer close(sent)
		send(sent)
	}()
	return <-done
}
