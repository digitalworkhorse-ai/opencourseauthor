package app

import (
	"errors"
	"time"
)

// A lock ends with the program that holds it, so a crash blocks nobody.

var errLocked = errors.New("another window of the program is saving, try again")

// lockWait is how long to wait for another window.
var lockWait = 5 * time.Second // tests shorten it

// retry calls try until it does not report errLocked any more.
func retry(try func() (func(), error)) (func(), error) {
	for end := time.Now().Add(lockWait); ; time.Sleep(10 * time.Millisecond) {
		unlock, err := try()
		if !errors.Is(err, errLocked) || time.Now().After(end) {
			return unlock, err
		}
	}
}
