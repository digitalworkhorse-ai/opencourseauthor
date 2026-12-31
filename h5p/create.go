package h5p

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Create makes a new package for the content type main, filled with the default
// values of the type in the given language. all must contain main and
// everything it needs.
func Create(title, language string, main *Library, all Libraries) (*Package, error) {
	content, err := main.Defaults(language)
	if err != nil {
		return nil, err
	}
	manifest, err := json.Marshal(map[string]any{
		"title": title, "language": "und", "defaultLanguage": language, "license": "U",
		"mainLibrary": main.MachineName, "embedTypes": []string{"div"},
		"preloadedDependencies": []Dependency{main.Dependency},
	})
	if err != nil {
		return nil, err
	}
	p := &Package{
		Manifest: Manifest{Title: title, MainLibrary: main.MachineName},
		media:    map[string][]byte{},
		docs:     map[string][]byte{manifestName: manifest, contentName: content},
		dirty:    map[string]bool{manifestName: true, contentName: true},
	}
	return p, p.AddLibraries(all)
}

// AddLibraries adds the libraries that the content uses and that are not in
// the package yet. Libraries that are already there are left alone.
func (p *Package) AddLibraries(all Libraries) error {
	own, err := p.Libraries()
	if err != nil {
		return err
	}
	listed, err := p.Dependencies()
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, d := range listed {
		known[d.String()] = true
	}
	var used []Dependency
	for _, d := range Used(p.docs[contentName], all) {
		if !known[d.String()] {
			used = append(used, d)
		}
	}
	if len(own) == 0 { // a new package
		used = append(used, listed...)
		listed, known = nil, map[string]bool{}
	}
	if len(used) == 0 {
		return nil
	}

	// The player needs all loaded libraries in the list.
	for _, lib := range all.Order(used) {
		if !known[lib.String()] {
			listed = append(listed, lib.Dependency)
		}
	}
	raw, err := json.Marshal(listed)
	if err != nil {
		return err
	}
	added := slices.Clip(p.files)
	folders := map[string]bool{}
	for _, lib := range own {
		folders[lib.Folder] = true
	}
	for _, lib := range all.closure(used) {
		if own[lib.String()] != nil {
			continue
		}
		if folders[lib.Folder] {
			return fmt.Errorf("the file has another version of %s", lib)
		}
		added = append(added, lib.sorted()...)
	}
	if err := p.apply(manifestName, []Edit{{Path: []any{"preloadedDependencies"}, Value: raw}}); err != nil {
		return err
	}
	p.files, p.libs = added, nil
	return nil
}

// Used returns the libraries that the content names, and those that are added
// because of a text, for example a formula.
func Used(content []byte, all Libraries) []Dependency {
	var used []Dependency
	if value, err := decode(content); err == nil {
		walk(value, func(name string) {
			if lib := all[name]; lib != nil && !slices.Contains(used, lib.Dependency) {
				used = append(used, lib.Dependency)
			}
		})
		for _, d := range all.addons(value) {
			if !slices.Contains(used, d) {
				used = append(used, d)
			}
		}
	}
	return used
}

// addons returns the libraries that are added because of a text.
func (l Libraries) addons(content any) []Dependency {
	var texts strings.Builder
	addTexts(&texts, content)
	var found []Dependency
	for _, name := range l.Names() {
		if lib := l[name]; lib.AddTo.matches(texts.String()) {
			found = append(found, lib.Dependency)
		}
	}
	return found
}

// Shown returns what the player loads: the libraries named in h5p.json, and
// those for formulas even if the file does not name them.
func (p *Package) Shown(all Libraries) ([]Dependency, error) {
	deps, err := p.Dependencies()
	if err != nil {
		return nil, err
	}
	content, err := decode(p.docs[contentName])
	if err != nil {
		return nil, err
	}
	for _, d := range all.addons(content) {
		if !slices.ContainsFunc(deps, func(other Dependency) bool { return other.MachineName == d.MachineName }) {
			deps = append(deps, d)
		}
	}
	return deps, nil
}

// walk calls found for every library that the content names.
func walk(value any, found func(string)) {
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			walk(item, found)
		}
	case map[string]any:
		if name, ok := v["library"].(string); ok {
			found(name)
		}
		for _, item := range v {
			walk(item, found)
		}
	}
}

// closure returns everything that deps need to be shown and edited.
func (l Libraries) closure(deps []Dependency) []*Library {
	var found []*Library
	seen := map[string]bool{}
	var add func([]Dependency)
	add = func(deps []Dependency) {
		for _, d := range deps {
			lib := l[d.String()]
			if lib == nil || seen[d.String()] {
				continue
			}
			seen[d.String()] = true
			found = append(found, lib)
			add(lib.PreloadedDependencies)
			add(lib.DynamicDependencies)
			add(lib.EditorDependencies)
		}
	}
	add(deps)
	return found
}

func (l *Library) sorted() []*zip.File {
	files := make([]*zip.File, 0, len(l.files))
	for _, f := range l.files {
		files = append(files, f)
	}
	slices.SortFunc(files, func(a, b *zip.File) int { return bytes.Compare([]byte(a.Name), []byte(b.Name)) })
	return files
}

// AddMedia adds a file to the content, for example "images/a.png". It is only
// saved if the content mentions it.
func (p *Package) AddMedia(name string, data []byte) error {
	full := "content/" + name
	if _, taken := p.media[full]; taken || p.File(full) != nil {
		return errors.New("this file name is taken")
	}
	p.media[full] = data
	return nil
}

// Media returns a file that was added since the last save.
func (p *Package) Media(name string) ([]byte, bool) {
	data, ok := p.media[name]
	return data, ok
}
