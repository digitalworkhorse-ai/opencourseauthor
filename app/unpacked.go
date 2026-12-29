package app

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"sync"
)

// maxBuffered is the size up to which files are unpacked in memory.
const maxBuffered = 8 << 20

// unpacked keeps large files from archives as temporary files. Players jump
// around in audio and video, which does not work in a compressed file.
type unpacked struct {
	mu    sync.Mutex
	files map[unpackedKey]*os.File
}

// The key survives saving, which opens the archive again.
type unpackedKey struct {
	name string
	sum  uint32
	size uint64
}

// open returns the content of f. It does not depend on the archive any more.
func (u *unpacked) open(f *zip.File) (io.ReadSeeker, error) {
	if f.UncompressedSize64 <= maxBuffered {
		src, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer src.Close()
		data, err := io.ReadAll(io.LimitReader(src, maxBuffered))
		return bytes.NewReader(data), err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	key := unpackedKey{f.Name, f.CRC32, f.UncompressedSize64}
	file := u.files[key]
	if file == nil {
		var err error
		if file, err = unpack(f); err != nil {
			return nil, err
		}
		if u.files == nil {
			u.files = map[unpackedKey]*os.File{}
		}
		u.files[key] = file
	}
	return io.NewSectionReader(file, 0, int64(f.UncompressedSize64)), nil
}

func unpack(f *zip.File) (*os.File, error) {
	src, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer src.Close()
	file, err := os.CreateTemp("", "opencourseauthor-*")
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(file, io.LimitReader(src, int64(f.UncompressedSize64))); err != nil {
		file.Close()
		os.Remove(file.Name())
		return nil, err
	}
	// Works while the file is open, except on Windows. There clear does it.
	os.Remove(file.Name())
	return file, nil
}

func (u *unpacked) clear() {
	u.mu.Lock()
	defer u.mu.Unlock()
	for key, file := range u.files {
		file.Close()
		os.Remove(file.Name())
		delete(u.files, key)
	}
}
