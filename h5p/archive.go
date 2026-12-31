package h5p

import (
	"archive/zip"
	"io/fs"
	"os"
	"sync"
)

// Sync writes a file to the disk before it is moved over another one. Tests
// replace it.
var Sync = (*os.File).Sync

// openFile is replaced by tests.
var openFile = os.Open

// archive is the file that a package reads from.
type archive struct {
	*zip.Reader
	source *source
}

// source reads a file that can be closed in between, because Windows cannot
// replace an open file. The next read opens it again. That also works when
// another program, a virus scanner for example, holds it for a while.
type source struct {
	mu     sync.Mutex
	path   string
	file   *os.File // nil: not open at the moment
	closed bool     // for good
}

func openArchive(path string) (*archive, error) {
	s := &source{path: path}
	file, err := openFile(path)
	if err != nil {
		return nil, err
	}
	s.file = file
	info, err := file.Stat()
	if err != nil {
		s.close()
		return nil, err
	}
	reader, err := zip.NewReader(s, info.Size())
	if err != nil {
		s.close()
		return nil, err
	}
	return &archive{reader, s}, nil
}

// open returns the open file, and opens it if needed.
func (s *source) open() (*os.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, fs.ErrClosed
	}
	if s.file != nil {
		return s.file, nil
	}
	file, err := openFile(s.path)
	if err != nil {
		return nil, err
	}
	// Should another program have changed the file meanwhile, the checksums in
	// the list of its files no longer fit, so nothing wrong gets saved.
	s.file = file
	return file, nil
}

func (s *source) ReadAt(p []byte, off int64) (int, error) {
	file, err := s.open()
	if err != nil {
		return 0, err
	}
	return file.ReadAt(p, off)
}

// release closes the file until the next read.
func (s *source) release() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	return err
}

func (s *source) close() error {
	err := s.release()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return err
}

// moved is called when the released file got another name.
func (s *source) moved(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path = path
}
