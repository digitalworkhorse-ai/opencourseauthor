package h5p

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"iter"
	"path"
	"strings"
)

// maxFile limits files that are read as a whole.
const maxFile = 200 << 20

// ErrTooLarge is returned for files that do not fit in memory.
var ErrTooLarge = errors.New("the file is too large")

// ReadFile returns the whole content of a file from an archive.
func ReadFile(f *zip.File) ([]byte, error) {
	if f.UncompressedSize64 > maxFile {
		return nil, fmt.Errorf("%s: %w", f.Name, ErrTooLarge)
	}
	r, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	return data, nil
}

// Media returns what the scripts and styles of the library may load later, for
// example pictures, sounds and fonts.
func (l *Library) Media() []*zip.File {
	loaded := map[string]bool{}
	for _, list := range [][]asset{l.PreloadedJS, l.PreloadedCSS} {
		for _, a := range list {
			loaded[path.Clean(a.Path)] = true
		}
	}
	var out []*zip.File
	for _, f := range l.sorted() {
		name := strings.TrimPrefix(f.Name, l.Folder+"/")
		ending := strings.ToLower(path.Ext(name))
		stem := strings.TrimSuffix(name, path.Ext(name))
		switch ending {
		case "", ".md", ".txt", ".map", ".eot", ".swf", ".ts", ".scss", ".less", ".yml", ".lock":
			continue
		case ".ttf", ".otf", ".svg", ".woff":
			// The same font in a newer format is enough.
			if l.files[stem+".woff2"] != nil || ending != ".woff" && l.files[stem+".woff"] != nil {
				continue
			}
		}
		if ending == ".json" && name != "library.json" || name == "icon.svg" || name == "presave.js" || name == "upgrades.js" || loaded[name] || f.FileInfo().IsDir() {
			continue
		}
		out = append(out, f)
	}
	return out
}

// UsedFiles returns the files in the folder "content" that the exercise
// mentions, by their name in this folder.
func (p *Package) UsedFiles() iter.Seq2[string, func() (io.ReadCloser, error)] {
	return func(yield func(string, func() (io.ReadCloser, error)) bool) {
		content, err := decode(p.docs[contentName])
		if err != nil {
			return
		}
		var all strings.Builder
		addTexts(&all, content)
		used := func(name string) bool { return strings.Contains(all.String(), path.Base(name)) }
		for _, name := range p.usedMedia() {
			if !yield(strings.TrimPrefix(name, "content/"), func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(p.media[name])), nil }) {
				return
			}
		}
		for _, f := range p.files {
			name, ok := strings.CutPrefix(f.Name, "content/")
			if !ok || f.Name == contentName || f.FileInfo().IsDir() || p.media[f.Name] != nil || !used(name) {
				continue
			}
			if !yield(name, f.Open) {
				return
			}
		}
	}
}

func addTexts(all *strings.Builder, value any) {
	switch v := value.(type) {
	case string:
		all.WriteString(v + "\n")
	case []any:
		for _, item := range v {
			addTexts(all, item)
		}
	case map[string]any:
		for _, item := range v {
			addTexts(all, item)
		}
	}
}
