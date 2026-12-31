// Package h5p reads and writes .h5p files without touching anything it does
// not understand.
package h5p

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	manifestName = "h5p.json"
	contentName  = "content/content.json"
	lumiName     = "content/config.json"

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
	Name     string // file name to suggest while there is no path

	path    string
	archive *archive          // nil for a new package
	files   []*zip.File       // from the archive and from added libraries
	libs    Libraries         // of files, as far as already read
	media   map[string][]byte // files added to the content since the last save
	docs    map[string][]byte // h5p.json and content/content.json
	dirty   map[string]bool
	closed  bool
}

// ErrDamaged is returned for files that are not H5P files or are incomplete.
var ErrDamaged = errors.New("not a complete H5P file")

// Open opens and checks a .h5p file. Call Close when done.
func Open(file string) (*Package, error) {
	archive, err := openArchive(file)
	if err != nil {
		if errors.Is(err, zip.ErrFormat) || errors.Is(err, io.ErrUnexpectedEOF) {
			err = fmt.Errorf("%w: %v", ErrDamaged, err)
		}
		return nil, fmt.Errorf("open %s: %w", filepath.Base(file), err)
	}
	p := &Package{
		path: file, archive: archive, files: archive.File,
		media: map[string][]byte{}, docs: map[string][]byte{}, dirty: map[string]bool{},
	}
	if err := p.load(); err != nil {
		archive.source.close()
		return nil, fmt.Errorf("open %s: %w: %v", filepath.Base(file), ErrDamaged, err)
	}
	return p, nil
}

// Read is Open for a file that is only in memory. It has no path.
func Read(name string, data []byte) (*Package, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("open %s: %w: %v", name, ErrDamaged, err)
	}
	p := &Package{
		Name: name, files: archive.File,
		media: map[string][]byte{}, docs: map[string][]byte{}, dirty: map[string]bool{},
	}
	if err := p.load(); err != nil {
		return nil, fmt.Errorf("open %s: %w: %v", name, ErrDamaged, err)
	}
	return p, nil
}

func (p *Package) load() error {
	seen := make(map[string]bool, len(p.files))
	for _, f := range p.files {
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
	p.docs[manifestName] = raw
	p.docs[contentName], err = p.readJSON(contentName)
	return err
}

// leftOut says which file is not saved again. Lumi notes for itself where the
// file is on the computer of the author, which is nobody else's business.
func (p *Package) leftOut(f *zip.File) bool {
	if f.Name != lumiName {
		return false
	}
	raw, err := readJSON(f)
	var config struct{ Path *string }
	return err == nil && json.Unmarshal(raw, &config) == nil && config.Path != nil
}

// File returns a file from the package, or nil. Edited JSON files are only
// available through Content and Manifest.
func (p *Package) File(name string) *zip.File {
	for _, f := range p.files {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// Path is the file the package was opened from or last saved to. It is empty
// for a new package.
func (p *Package) Path() string { return p.path }

// Dirty reports whether there are unsaved changes.
func (p *Package) Dirty() bool { return len(p.dirty) > 0 }

func (p *Package) readJSON(name string) ([]byte, error) {
	f := p.File(name)
	if f == nil {
		return nil, fmt.Errorf("%s: %w", name, fs.ErrNotExist)
	}
	return readJSON(f)
}

func readJSON(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, maxJSONSize+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	if len(raw) > maxJSONSize {
		return nil, fmt.Errorf("%s is too large", f.Name)
	}
	raw = bytes.TrimPrefix(raw, []byte("\ufeff"))
	if !json.Valid(raw) {
		return nil, fmt.Errorf("%s is not valid JSON", f.Name)
	}
	return raw, nil
}

// Content returns a copy of content/content.json.
func (p *Package) Content() []byte { return bytes.Clone(p.docs[contentName]) }

// Edit replaces the value at Path in the content.
type Edit struct {
	Path  []any           `json:"path"` // object keys (string) or list positions (int)
	Value json.RawMessage `json:"value"`
}

// Apply runs all edits or none. Everything outside the edited values keeps its
// exact bytes. A missing last key is added to its object.
func (p *Package) Apply(edits ...Edit) error { return p.apply(contentName, edits) }

func (p *Package) apply(name string, edits []Edit) error {
	doc := p.docs[name]
	for _, e := range edits {
		if len(e.Path) == 0 || !json.Valid(e.Value) {
			return errors.New("invalid edit")
		}
		next, err := replace(doc, e.Path, e.Value)
		if err != nil {
			return err
		}
		doc = next
	}
	p.set(name, doc)
	return nil
}

func (p *Package) set(name string, doc []byte) {
	if !bytes.Equal(p.docs[name], doc) {
		p.docs[name] = doc
		p.dirty[name] = true
	}
}

// SetContent replaces the whole content, as the H5P editor does.
func (p *Package) SetContent(raw json.RawMessage) error {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return errors.New("content must be a JSON object")
	}
	same, err := equalJSON(p.docs[contentName], raw)
	if err != nil {
		return err
	}
	if !same {
		p.set(contentName, bytes.Clone(raw))
	}
	return nil
}

var metadataFields = []string{
	"title", "a11yTitle", "license", "licenseVersion", "licenseExtras", "yearFrom", "yearTo",
	"source", "authors", "authorComments", "changes", "defaultLanguage",
}

// SetMetadata updates the known metadata fields in h5p.json and leaves all
// other fields alone.
func (p *Package) SetMetadata(raw json.RawMessage) error {
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return fmt.Errorf("metadata: %w", err)
	}
	var edits []Edit
	for _, name := range metadataFields {
		value, given := values[name]
		if !given {
			continue
		}
		start, end, err := locate(p.docs[manifestName], []any{name})
		if err != nil {
			// The H5P editor sends empty values for fields nobody filled in.
			if v := string(value); v == "null" || v == `""` || v == "[]" {
				continue
			}
		} else if same, _ := equalJSON(p.docs[manifestName][start:end], value); same {
			continue
		}
		edits = append(edits, Edit{Path: []any{name}, Value: value})
	}
	if err := p.apply(manifestName, edits); err != nil {
		return err
	}
	return json.Unmarshal(p.docs[manifestName], &p.Manifest)
}

// SetText replaces one text value in the content.
func (p *Package) SetText(value string, path ...any) error {
	start, end, err := locate(p.docs[contentName], path)
	if err != nil {
		return err
	}
	var old string
	if json.Unmarshal(p.docs[contentName][start:end], &old) != nil {
		return fmt.Errorf("%v is not a text", path)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return p.Apply(Edit{Path: path, Value: encoded})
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
	if p.closed {
		return errors.New("package is closed")
	}
	if err := p.ready(); err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		if !IsRegular(path, info.Mode()) {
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
	if err := Sync(tmp); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := p.verify(tmp.Name()); err != nil {
		return fmt.Errorf("check written file: %w", err)
	}

	// Everything that could fail is read before the file is moved. Afterwards
	// it is written, and another program may hold it for a while.
	next, err := openArchive(tmp.Name())
	if err != nil {
		return err
	}
	libs, err := ReadLibraries(next.File)
	if err != nil {
		next.source.close()
		return err
	}
	// Windows cannot replace a file that is still open.
	next.source.release()
	if p.archive != nil {
		p.archive.source.release()
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		next.source.close()
		p.ready() // or with the next read
		return err
	}
	if p.archive != nil {
		p.archive.source.close()
	}
	next.source.moved(path)
	p.archive, p.files, p.libs, p.path = next, next.File, libs, path
	p.ready() // or with the next read
	// Files that were added but are not used stay available for undo.
	for name := range p.media {
		if p.File(name) != nil {
			delete(p.media, name)
		}
	}
	p.dirty = map[string]bool{}
	return nil
}

// Copy writes the package as it is now to path. The package itself goes on
// without a file there.
func (p *Package) Copy(path string) error {
	if p.closed {
		return errors.New("package is closed")
	}
	if err := p.ready(); err != nil {
		return err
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
	if err := Sync(tmp); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ready opens the file of the package again if Save closed it. Without this, a
// file that cannot be opened would pass for one without the path of Lumi.
func (p *Package) ready() error {
	if p.archive == nil {
		return nil
	}
	_, err := p.archive.source.open()
	return err
}

// usedMedia returns the added files that the content mentions.
func (p *Package) usedMedia() []string {
	var names []string
	for name := range p.media {
		if bytes.Contains(p.docs[contentName], []byte(path.Base(name))) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func (p *Package) fileCount() int {
	n := len(p.usedMedia())
	for _, f := range p.files {
		if !p.leftOut(f) {
			n++
		}
	}
	for name := range p.docs {
		if p.File(name) == nil {
			n++
		}
	}
	return n
}

func (p *Package) write(w io.Writer) error {
	out := zip.NewWriter(w)
	if p.archive != nil {
		if err := out.SetComment(p.archive.Comment); err != nil {
			return err
		}
	}
	create := func(name string, modified time.Time, data []byte) error {
		dst, err := out.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: modified})
		if err == nil {
			_, err = dst.Write(data)
		}
		return err
	}
	for _, name := range []string{manifestName, contentName} {
		if p.File(name) == nil {
			if err := create(name, time.Now(), p.docs[name]); err != nil {
				return err
			}
		}
	}
	for _, name := range p.usedMedia() {
		if err := create(name, time.Now(), p.media[name]); err != nil {
			return err
		}
	}
	for _, f := range p.files {
		if p.leftOut(f) {
			continue
		}
		if !p.dirty[f.Name] {
			// Copies the stored bytes without unpacking them.
			if err := out.Copy(f); err != nil {
				return fmt.Errorf("%s: %w", f.Name, err)
			}
			continue
		}
		if err := create(f.Name, f.Modified, p.docs[f.Name]); err != nil {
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
	if len(written.files) != p.fileCount() {
		return errors.New("files are missing")
	}
	for name, doc := range p.docs {
		if !bytes.Equal(written.docs[name], doc) {
			return fmt.Errorf("%s differs", name)
		}
	}
	for _, f := range written.files {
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
	if p.closed || p.archive == nil {
		p.closed = true
		return nil
	}
	p.closed = true
	return p.archive.source.close()
}
