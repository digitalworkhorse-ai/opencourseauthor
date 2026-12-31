//go:build linux || darwin

package app

import (
	"errors"
	"os"
	"syscall"
)

// lockFile locks the file name for this caller and returns how to unlock it.
func lockFile(name string) (func(), error) {
	file, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	unlock, err := retry(func() (func(), error) {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if errors.Is(err, syscall.EWOULDBLOCK) {
			err = errLocked
		}
		return func() { file.Close() }, err
	})
	if err != nil {
		file.Close()
		return nil, err
	}
	return unlock, nil
}
