package app

import (
	"errors"
	"syscall"
)

// lockFile opens the file name so that nobody else can open it, and returns how
// to unlock it.
func lockFile(name string) (func(), error) {
	path, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	return retry(func() (func(), error) {
		file, err := syscall.CreateFile(path, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if errors.Is(err, syscall.Errno(32)) { // ERROR_SHARING_VIOLATION
			return nil, errLocked
		}
		if err != nil {
			return nil, err
		}
		return func() { syscall.CloseHandle(file) }, nil
	})
}
