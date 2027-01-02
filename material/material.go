// Package material reads the files that people keep for their courses: it finds
// them in folders, takes the text out of documents and picks the passages that
// belong to a task. Files are only read, never changed.
package material

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"

	"golang.org/x/text/encoding/charmap"
)

// Kinds of files.
const (
	Document = "document"
	Picture  = "picture"
	Video    = "video"
)

var kinds = map[string]string{
	".pdf": Document, ".docx": Document, ".pptx": Document, ".odt": Document, ".odp": Document, ".txt": Document, ".srt": Document, ".vtt": Document, ".md": Document,
	".png": Picture, ".jpg": Picture, ".jpeg": Picture, ".gif": Picture,
	".mp4": Video, ".webm": Video,
}

// Endings returns all endings that can be used, for file dialogs.
func Endings() []string {
	var list []string
	for ending := range kinds {
		list = append(list, ending)
	}
	slices.Sort(list)
	return list
}

const (
	maxFiles    = 3000
	maxVisits   = 50000
	maxOthers   = 200
	maxDocument = 100 << 20
	maxText     = 4 << 20 // of one document
)

// File is one file that can be used.
type File struct {
	Path     string
	Kind     string
	Size     int64
	Modified time.Time
}

// Find lists the files at a path, which is a file or a folder with everything
// below it. Hidden files and links are left out.
func Find(path string) ([]File, error) {
	list, _, _, err := walk(path, false)
	return list, err
}

// Folder is what Scan found in a folder.
type Folder struct {
	Path   string   // of the folder itself, not of a link to it
	Files  []File   // that can be used
	Others []string // paths of files that cannot be used
	Cut    bool     // the folder is too large to list everything
}

// Scan is Find for a folder that somebody wants to look at. It also names the
// files that cannot be used.
func Scan(path string) (Folder, error) {
	// A link that somebody chose is followed, links inside the folder are not.
	if info, err := os.Lstat(path); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return Folder{}, err
		}
	}
	// A folder that may not be read is not empty.
	if _, err := os.ReadDir(path); err != nil {
		return Folder{}, err
	}
	files, others, cut, err := walk(path, true)
	return Folder{filepath.Clean(path), files, others, cut}, err
}

// Some programs save a document as a folder. It is one file for the user.
var bundles = map[string]bool{".pages": true, ".key": true, ".numbers": true, ".rtfd": true}

// System files that Windows hides without a dot.
var system = map[string]bool{"desktop.ini": true, "thumbs.db": true}

func walk(path string, scan bool) (list []File, others []string, cut bool, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, false, err
	}
	add := func(path string, info fs.FileInfo) {
		name := filepath.Base(path)
		kind := kinds[strings.ToLower(filepath.Ext(name))]
		if !h5p.IsRegular(path, info.Mode()) || strings.HasPrefix(name, "~$") { // Word leaves these while it is open
			return
		}
		if kind != "" {
			list = append(list, File{path, kind, info.Size(), info.ModTime()})
		} else if scan && !system[strings.ToLower(name)] {
			if len(others) < maxOthers {
				others = append(others, path)
			} else {
				cut = true
			}
		}
	}
	if !info.IsDir() {
		add(path, info)
		return list, others, cut, nil
	}
	visits := 0
	filepath.WalkDir(path, func(here string, entry fs.DirEntry, err error) error {
		if visits++; visits > maxVisits || len(list) >= maxFiles {
			cut = true
			return filepath.SkipAll
		}
		if err != nil {
			return nil // a folder that may not be read
		}
		if here != path && strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if scan && entry.IsDir() && here != path && bundles[strings.ToLower(filepath.Ext(here))] {
			others = append(others, here)
			return filepath.SkipDir
		}
		if !entry.IsDir() {
			if info, err := entry.Info(); err == nil {
				add(here, info)
			}
		}
		return nil
	})
	return list, others, cut, nil
}

// Page is a part of a document. Number is the page or slide, 0 if the document
// does not tell.
type Page struct {
	Number int
	Text   string
}

// ErrNoText says that there is nothing to read, as in a scan.
var ErrNoText = errors.New("there is no text in this document")

// Reader takes the text out of documents and remembers it.
type Reader struct {
	mu   sync.Mutex
	read map[string]result
	pdf  pdfReader
}

type result struct {
	file  File
	pages []Page
	err   error
}

// Pages returns the text of a document.
func (r *Reader) Pages(file File) ([]Page, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.read[file.Path]; ok && old.file.Size == file.Size && old.file.Modified.Equal(file.Modified) {
		return old.pages, old.err
	}
	pages, err := r.pages(file)
	if err == nil && len(pages) == 0 {
		err = ErrNoText
	}
	if r.read == nil {
		r.read = map[string]result{}
	}
	r.read[file.Path] = result{file, pages, err}
	return pages, err
}

func (r *Reader) pages(file File) ([]Page, error) {
	if file.Size > maxDocument {
		return nil, errors.New("this document is too large")
	}
	raw, err := os.ReadFile(file.Path)
	if err != nil {
		return nil, err
	}
	var pages []Page
	switch strings.ToLower(filepath.Ext(file.Path)) {
	case ".pdf":
		pages, err = r.pdf.pages(raw)
	case ".docx":
		pages, err = word(raw)
	case ".pptx":
		pages, err = slides(raw)
	case ".odt", ".odp":
		pages, err = openDocument(raw)
	default:
		if !utf8.Valid(raw) {
			raw, _ = charmap.Windows1252.NewDecoder().Bytes(raw)
		}
		pages = []Page{{Text: string(raw)}}
	}
	return tidy(pages), err
}

// tidy joins blanks and leaves out empty pages.
func tidy(pages []Page) []Page {
	var list []Page
	total := 0
	for _, page := range pages {
		var lines []string
		for line := range strings.Lines(strings.ReplaceAll(page.Text, "\r", "\n")) {
			if line = strings.Join(strings.Fields(strings.ToValidUTF8(line, "")), " "); line != "" {
				lines = append(lines, line)
			}
		}
		page.Text = strings.Join(lines, "\n")
		if total += len(page.Text); total > maxText {
			break
		}
		if page.Text != "" {
			list = append(list, page)
		}
	}
	return list
}

// Kind tells what a file is by its ending, "" if it cannot be used.
func Kind(name string) string { return kinds[strings.ToLower(filepath.Ext(name))] }
