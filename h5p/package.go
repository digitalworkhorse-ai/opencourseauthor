// Package h5p reads and writes .h5p files without touching anything it does
// not understand.
package h5p

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	manifestName = "h5p.json"
	contentName  = "content/content.json"

	// maxJSONSize protects against archives that unpack to huge JSON files.
	maxJSONSize = 64 << 20
)

// Manifest holds the fields of h5p.json that we use.
type Manifest struct {
	Title       string `json:"title"`
	MainLibrary string `json:"mainLibrary"`
}

// Package is an opened .h5p file.
type Package struct {
	Manifest Manifest

	path    string
	archive *zip.ReadCloser
	content []byte
	dirty   bool
}

// Open opens and checks a .h5p file. Call Close when done.
func Open(path string) (*Package, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", filepath.Base(path), err)
	}
	p := &Package{path: path, archive: archive}
	if err := p.load(); err != nil {
		archive.Close()
		return nil, fmt.Errorf("open %s: %w", filepath.Base(path), err)
	}
	return p, nil
}

func (p *Package) load() error {
	seen := make(map[string]bool, len(p.archive.File))
	for _, f := range p.archive.File {
		if !fs.ValidPath(strings.TrimSuffix(f.Name, "/")) || strings.Contains(f.Name, `\`) {
			return fmt.Errorf("unsafe file name %q", f.Name)
		}
		if seen[f.Name] {
			return fmt.Errorf("duplicate file %q", f.Name)
		}
		seen[f.Name] = true
	}
	raw, err := p.readJSON(manifestName)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &p.Manifest); err != nil {
		return fmt.Errorf("%s: %w", manifestName, err)
	}
	if p.Manifest.MainLibrary == "" {
		return fmt.Errorf("%s: mainLibrary is missing", manifestName)
	}
	p.content, err = p.readJSON(contentName)
	return err
}

func (p *Package) readJSON(name string) ([]byte, error) {
	for _, f := range p.archive.File {
		if f.Name != name {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		defer r.Close()
		raw, err := io.ReadAll(io.LimitReader(r, maxJSONSize+1))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if len(raw) > maxJSONSize {
			return nil, fmt.Errorf("%s is too large", name)
		}
		if !json.Valid(raw) {
			return nil, fmt.Errorf("%s is not valid JSON", name)
		}
		return raw, nil
	}
	return nil, fmt.Errorf("%s: %w", name, fs.ErrNotExist)
}

// Content returns a copy of content/content.json.
func (p *Package) Content() []byte { return append([]byte(nil), p.content...) }

// SetText replaces one text value in the content. Path elements are object
// keys (string) or list positions (int). All other bytes stay as they are.
func (p *Package) SetText(value string, path ...any) error {
	start, end, err := locate(p.content, path)
	if err != nil {
		return err
	}
	var old string
	if json.Unmarshal(p.content[start:end], &old) != nil {
		return fmt.Errorf("%v is not a text", path)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	next := make([]byte, 0, len(p.content)+len(encoded))
	next = append(next, p.content[:start]...)
	next = append(next, encoded...)
	p.content = append(next, p.content[end:]...)
	p.dirty = true
	return nil
}

// Save writes the package to path. The new file is written next to the target,
// read back completely and only then moved into place, so a failed save never
// damages an existing file.
func (p *Package) Save(path string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("save %s: %w", filepath.Base(path), err)
		}
	}()
	if p.archive == nil {
		return errors.New("package is closed")
	}
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("target is not a regular file")
		}
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".opencourseauthor-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no effect once the file has been moved
	defer tmp.Close()

	if err := p.write(tmp); err != nil {
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := p.verify(tmp.Name()); err != nil {
		return fmt.Errorf("check written file: %w", err)
	}

	// Windows cannot replace a file that is still open.
	p.archive.Close()
	p.archive = nil
	if err := os.Rename(tmp.Name(), path); err != nil {
		if archive, openErr := zip.OpenReader(p.path); openErr == nil {
			p.archive = archive
		}
		return err
	}
	archive, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	p.archive, p.path, p.dirty = archive, path, false
	return nil
}

func (p *Package) write(w io.Writer) error {
	out := zip.NewWriter(w)
	if err := out.SetComment(p.archive.Comment); err != nil {
		return err
	}
	for _, f := range p.archive.File {
		if f.Name != contentName || !p.dirty {
			// Copies the stored bytes without unpacking them.
			if err := out.Copy(f); err != nil {
				return fmt.Errorf("%s: %w", f.Name, err)
			}
			continue
		}
		dst, err := out.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate, Modified: f.Modified})
		if err != nil {
			return err
		}
		if _, err := dst.Write(p.content); err != nil {
			return err
		}
	}
	return out.Close()
}

// verify reads every file in the archive, which also checks the checksums.
func (p *Package) verify(path string) error {
	written, err := Open(path)
	if err != nil {
		return err
	}
	defer written.Close()
	if string(written.content) != string(p.content) || len(written.archive.File) != len(p.archive.File) {
		return errors.New("content differs")
	}
	for _, f := range written.archive.File {
		r, err := f.Open()
		if err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
		_, err = io.Copy(io.Discard, r)
		r.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
	}
	return nil
}

// Close releases the file. Unsaved changes are lost.
func (p *Package) Close() error {
	if p.archive == nil {
		return nil
	}
	err := p.archive.Close()
	p.archive = nil
	return err
}
