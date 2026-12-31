package app

import (
	"os"
	"path/filepath"
	"sync"
)

// Start is the file that the program was started with.
type Start struct {
	// Err is why it could not be opened. The window tells the user.
	Err error

	mu   sync.Mutex
	file string // empty: no file, or its event has come
}

// OpenAtStart opens the file from the command line. A file that cannot be
// opened does not end the program.
func (s *Server) OpenAtStart(file string) *Start {
	return &Start{Err: s.Open(file), file: file}
}

// Repeats reports whether the system asks to open the file from the command
// line, which was done already. Windows and Linux send this once for a .h5p
// file as the only argument. Later requests for the same file count again.
func (start *Start) Repeats(file string) bool {
	if start == nil {
		return false
	}
	start.mu.Lock()
	defer start.mu.Unlock()
	if start.file == "" || !samePath(start.file, file) {
		return false
	}
	start.file = ""
	return true
}

// samePath also knows a file that is not there, and macOS names one with its
// whole path.
func samePath(a, b string) bool {
	full := func(name string) string {
		if abs, err := filepath.Abs(name); err == nil {
			return abs
		}
		return name
	}
	if full(a) == full(b) {
		return true
	}
	one, errA := os.Stat(a)
	two, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(one, two)
}
