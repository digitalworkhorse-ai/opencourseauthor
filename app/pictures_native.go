//go:build !js

package app

import (
	"errors"
	"io"
	"net"
	"syscall"
)

// unreachable tells whether a request failed because there is no connection, and
// not because the server does not answer.
func unreachable(err error, connected bool) bool {
	var slow net.Error
	answering := errors.As(err, &slow) && slow.Timeout() || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET)
	return !connected || !answering
}
