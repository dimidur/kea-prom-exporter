package main

import (
	"errors"
	"net"
	"os"
	"syscall"
	"testing"
)

// Tests for listen.go: why --listen could not be bound, said without its
// value.

func TestAFailedBindIsReportedWithoutTheAddress(t *testing.T) {
	// The address may be a password pasted into the wrong setting, so a
	// failed bind names --listen and keeps only a cause that holds no
	// address, found by the error's type: an address that does not parse or
	// resolve is not a valid one, and a system call's refusal is kept, still
	// matched by errors.Is.
	opError := func(cause error) error {
		return &net.OpError{Op: "listen", Net: "tcp", Addr: &net.TCPAddr{Port: 9547}, Err: cause}
	}
	cases := []struct {
		name      string
		err       error
		want      string
		wantCause error
	}{
		{"an address that does not parse", opError(&net.AddrError{Err: "missing port in address", Addr: sentinelPassword}), errListenAddress.Error(), errListenAddress},
		{"a host that does not resolve", opError(&net.DNSError{Err: "no such host", Name: sentinelPassword}), errListenAddress.Error(), errListenAddress},
		{"an address in use", opError(os.NewSyscallError("bind", syscall.EADDRINUSE)), "--listen: bind: address already in use", syscall.EADDRINUSE},
		{"anything else", errors.New("listen " + sentinelPassword + ": refused"), errListen.Error(), errListen},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			err := testCase.err

			// Act
			reported := listenFailure(err)

			// Assert
			if reported.Error() != testCase.want || !errors.Is(reported, testCase.wantCause) {
				t.Errorf("listenFailure = %v, want %q matching %v", reported, testCase.want, testCase.wantCause)
			}
		})
	}
}

func TestTheRealListenErrorIsTheKindTheClassifierExpects(t *testing.T) {
	// listenFailure reads the error's type, so the error net.Listen really
	// returns for an address with no port must still be one it recognises,
	// or a Go release that changed it would send the address to the log.
	// The address fails to parse before anything is bound.

	// Arrange
	address := sentinelPassword

	// Act
	_, err := net.Listen("tcp", address)
	reported := listenFailure(err)

	// Assert
	if !errors.Is(reported, errListenAddress) || holdsSecret(reported.Error()) {
		t.Errorf("listenFailure(%v) = %v, want %v", err, reported, errListenAddress)
	}
}
