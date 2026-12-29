package h5p

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
)

// Dependency names a library version.
type Dependency struct {
	MachineName  string  `json:"machineName"`
	MajorVersion version `json:"majorVersion"`
	MinorVersion version `json:"minorVersion"`
}

// version accepts numbers and texts, because real files contain both.
type version string

func (v *version) UnmarshalJSON(raw []byte) error {
	var n json.Number
	if err := json.Unmarshal(raw, &n); err != nil {
		return err
	}
	*v = version(n)
	return nil
}

func (v version) MarshalJSON() ([]byte, error) { return []byte(v), nil }

func (d Dependency) String() string {
	return fmt.Sprintf("%s %s.%s", d.MachineName, d.MajorVersion, d.MinorVersion)
}

type asset struct {
	Path string `json:"path"`
}

// Library is a content type or building block that comes with the package.
type Library struct {
	Dependency
	Title                 string       `json:"title"`
	MetadataSettings      any          `json:"metadataSettings"`
	PreloadedJS           []asset      `json:"preloadedJs"`
	PreloadedCSS          []asset      `json:"preloadedCss"`
	PreloadedDependencies []Dependency `json:"preloadedDependencies"`
	DynamicDependencies   []Dependency `json:"dynamicDependencies"`
	EditorDependencies    []Dependency `json:"editorDependencies"`

	Folder string `json:"-"`
}

// Assets returns the script and style files relative to the package.
func (l *Library) Assets() (scripts, styles []string) {
	for _, a := range l.PreloadedJS {
		scripts = append(scripts, path.Join(l.Folder, a.Path))
	}
	for _, a := range l.PreloadedCSS {
		styles = append(styles, path.Join(l.Folder, a.Path))
	}
	return scripts, styles
}

// Libraries maps "H5P.MultiChoice 1.16" to the library in the package.
type Libraries map[string]*Library

// Libraries reads all libraries in the package.
func (p *Package) Libraries() (Libraries, error) {
	all := Libraries{}
	for _, f := range p.archive.File {
		folder, file := path.Split(f.Name)
		if file != "library.json" || strings.Count(folder, "/") != 1 {
			continue
		}
		raw, err := p.readJSON(f.Name)
		if err != nil {
			return nil, err
		}
		lib := &Library{Folder: strings.TrimSuffix(folder, "/")}
		if err := json.Unmarshal(raw, lib); err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		all[lib.String()] = lib
	}
	return all, nil
}

// Names returns all library names in a fixed order.
func (l Libraries) Names() []string {
	names := make([]string, 0, len(l))
	for name := range l {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Order returns the given libraries and what they need, dependencies first.
func (l Libraries) Order(deps []Dependency) []*Library {
	var ordered []*Library
	seen := map[string]bool{}
	var add func([]Dependency)
	add = func(deps []Dependency) {
		for _, d := range deps {
			lib := l[d.String()]
			if lib == nil || seen[d.String()] {
				continue
			}
			seen[d.String()] = true
			add(lib.PreloadedDependencies)
			ordered = append(ordered, lib)
		}
	}
	add(deps)
	return ordered
}

// EditorOrder returns the libraries that the editor form of lib needs.
func (l Libraries) EditorOrder(lib *Library) []*Library {
	var deps []Dependency
	visited := map[string]bool{}
	var walk func(*Library)
	walk = func(lib *Library) {
		if visited[lib.String()] {
			return
		}
		visited[lib.String()] = true
		for _, d := range append(append([]Dependency(nil), lib.DynamicDependencies...), lib.PreloadedDependencies...) {
			if next := l[d.String()]; next != nil {
				walk(next)
			}
		}
		deps = append(deps, lib.EditorDependencies...)
	}
	walk(lib)
	return l.Order(deps)
}

// ReadText returns a file as text, for example a translation. It returns
// false if the file does not exist or is no valid JSON.
func (p *Package) ReadText(name string) (string, bool) {
	raw, err := p.readJSON(name)
	return string(raw), err == nil
}

// Dependencies returns the libraries named in h5p.json.
func (p *Package) Dependencies() ([]Dependency, error) {
	var m struct {
		PreloadedDependencies []Dependency `json:"preloadedDependencies"`
	}
	err := json.Unmarshal(p.docs[manifestName], &m)
	return m.PreloadedDependencies, err
}

// Metadata returns the metadata fields of h5p.json.
func (p *Package) Metadata() map[string]json.RawMessage {
	var all map[string]json.RawMessage
	json.Unmarshal(p.docs[manifestName], &all) // checked when opening
	found := map[string]json.RawMessage{}
	for _, name := range metadataFields {
		if value, ok := all[name]; ok {
			found[name] = value
		}
	}
	return found
}

// Languages returns the languages a library is translated to.
func (p *Package) Languages(lib *Library) []string {
	found := []string{"en"}
	for _, f := range p.archive.File {
		dir, file := path.Split(f.Name)
		if name, ok := strings.CutSuffix(file, ".json"); ok && dir == lib.Folder+"/language/" && name != "en" && !strings.HasPrefix(name, ".") {
			found = append(found, name)
		}
	}
	return found
}
