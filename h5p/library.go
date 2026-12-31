package h5p

import (
	"archive/zip"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"sort"
	"strconv"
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

// flag is 0 or 1, as a number or a text.
type flag int

func (f *flag) UnmarshalJSON(raw []byte) error {
	*f = 0
	if s := string(raw); s == "1" || s == `"1"` || s == "true" {
		*f = 1
	}
	return nil
}

// addTo is set for libraries that no content names, such as the one for
// formulas. They are added when a text of the content matches.
type addTo struct {
	Content struct {
		Types []struct {
			Text struct {
				Regex string `json:"regex"`
			} `json:"text"`
		} `json:"types"`
	} `json:"content"`
}

func (a addTo) matches(text string) bool {
	for _, t := range a.Content.Types {
		pattern := strings.Trim(t.Text.Regex, "/")
		if pattern == "" {
			continue
		}
		if found, err := regexp.Compile(pattern); err == nil && found.MatchString(text) {
			return true
		}
	}
	return false
}

type asset struct {
	Path string `json:"path"`
}

// Library is a content type or building block that comes with the package.
type Library struct {
	Dependency
	Title                 string       `json:"title"`
	Runnable              flag         `json:"runnable"`
	MetadataSettings      any          `json:"metadataSettings"`
	PreloadedJS           []asset      `json:"preloadedJs"`
	PreloadedCSS          []asset      `json:"preloadedCss"`
	PreloadedDependencies []Dependency `json:"preloadedDependencies"`
	DynamicDependencies   []Dependency `json:"dynamicDependencies"`
	EditorDependencies    []Dependency `json:"editorDependencies"`
	AddTo                 addTo        `json:"addTo"`

	Folder string               `json:"-"`
	files  map[string]*zip.File // by name within the folder

	formCache form
}

// File returns a file of the library, or nil.
func (l *Library) File(name string) *zip.File { return l.files[name] }

// ReadText returns a file as text, for example a translation. It returns
// false if the file does not exist or is no valid JSON.
func (l *Library) ReadText(name string) (string, bool) {
	f := l.files[name]
	if f == nil {
		return l.withMissing(name, nil)
	}
	raw, err := readJSON(f)
	if err != nil {
		return "", false
	}
	return l.withMissing(name, raw)
}

// Languages returns the languages the library is translated to.
func (l *Library) Languages() []string {
	found := []string{}
	for file := range l.files {
		dir, base := path.Split(file)
		if name, ok := strings.CutSuffix(base, ".json"); ok && dir == "language/" && name != "en" && !strings.HasPrefix(name, ".") {
			found = append(found, name)
		}
	}
	for name := range missing()[l.MachineName] {
		if l.files["language/"+name+".json"] == nil {
			found = append(found, name)
		}
	}
	sort.Strings(found)
	return append([]string{"en"}, found...)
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
	if p.libs != nil {
		return maps.Clone(p.libs), nil
	}
	return ReadLibraries(p.files)
}

// ReadLibraries finds the libraries among the files of an archive.
func ReadLibraries(files []*zip.File) (Libraries, error) {
	folders := map[string]map[string]*zip.File{}
	for _, f := range files {
		folder, name, ok := strings.Cut(f.Name, "/")
		if !ok || name == "" || folder == "content" {
			continue
		}
		if folders[folder] == nil {
			folders[folder] = map[string]*zip.File{}
		}
		folders[folder][name] = f
	}
	all := Libraries{}
	for folder, files := range folders {
		if files["library.json"] == nil {
			continue
		}
		raw, err := readJSON(files["library.json"])
		if err != nil {
			return nil, err
		}
		lib := &Library{Folder: folder, files: files}
		if err := json.Unmarshal(raw, lib); err != nil {
			return nil, fmt.Errorf("%s/library.json: %w", folder, err)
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

// Newest returns the newest version of every content type that can stand on its
// own.
func (l Libraries) Newest() Libraries {
	number := func(v version) int { n, _ := strconv.Atoi(string(v)); return n }
	best := map[string]*Library{}
	for _, lib := range l {
		if lib.Runnable != 1 {
			continue
		}
		old := best[lib.MachineName]
		if old == nil || cmp.Or(
			cmp.Compare(number(lib.MajorVersion), number(old.MajorVersion)),
			cmp.Compare(number(lib.MinorVersion), number(old.MinorVersion))) > 0 {
			best[lib.MachineName] = lib
		}
	}
	found := Libraries{}
	for _, lib := range best {
		found[lib.String()] = lib
	}
	return found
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
