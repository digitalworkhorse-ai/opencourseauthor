//go:build linux || darwin

package app

import (
	"errors"
	"os"
	"syscall"
)

// tryLockFile is lockFile without waiting: it reports errLocked at once.
func tryLockFile(name string) (func(), error) {
	file, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := flock(file); err != nil {
		file.Close()
		return nil, err
	}
	return func() { file.Close() }, nil
}

func flock(file *os.File) error {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return errLocked
	}
	return err
}

// lockFile locks the file name for this caller and returns how to unlock it.
func lockFile(name string) (func(), error) {
	file, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	unlock, err := retry(func() (func(), error) {
		return func() { file.Close() }, flock(file)
	})
	if err != nil {
		file.Close()
		return nil, err
	}
	return unlock, nil
}
