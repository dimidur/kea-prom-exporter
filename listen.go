package main

// Saying why --listen could not be bound, without its value.
//
// One reason to change: what a failed bind reports.

import (
	"errors"
	"fmt"
	"net"
	"os"
)

// Why --listen could not be bound, said without the address: a value pasted
// into the wrong setting may be a password.
var (
	errListenAddress = errors.New("--listen is not a valid address")
	errListen        = errors.New("could not listen on --listen")
)

// listenFailure says why binding --listen failed with err, by the error's
// type, quoting no part of the address: an address that does not parse or
// resolve is errListenAddress, a system call's refusal, such as an address
// already in use, is kept, since it holds no address, and anything else is
// errListen.
func listenFailure(err error) error {
	var addrErr *net.AddrError
	var dnsErr *net.DNSError
	var syscallErr *os.SyscallError
	switch {
	case errors.As(err, &addrErr), errors.As(err, &dnsErr):
		return errListenAddress
	case errors.As(err, &syscallErr):
		return fmt.Errorf("--listen: %w", syscallErr)
	default:
		return errListen
	}
}
