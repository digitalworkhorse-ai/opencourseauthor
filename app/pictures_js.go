//go:build js

package app

import (
	"context"
	"errors"
	"syscall/js"
)

// unreachable tells whether there is no connection. A browser does not say why a
// request failed: an overloaded server whose answer lacks the permission for
// other websites looks like no network. So it is asked whether it is offline.
func unreachable(err error, _ bool) bool {
	online := js.Global().Get("navigator").Get("onLine")
	return !errors.Is(err, context.DeadlineExceeded) && online.Type() == js.TypeBoolean && !online.Bool()
}
