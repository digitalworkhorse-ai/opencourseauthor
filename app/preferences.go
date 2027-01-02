package app

// What new exercises get, as the settings say. An exercise that is there
// already is never changed by it.

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
	"github.com/digitalworkhorse-ai/opencourseauthor/lang"
)

// preferences are part of the settings. The zero value is the default.
type preferences struct {
	ExerciseLanguage looseText   `json:"exerciseLanguage,omitempty"` // empty: as the program
	Author           looseText   `json:"author,omitempty"`
	License          looseText   `json:"license,omitempty"` // empty: none
	NoRetry          looseSwitch `json:"noRetry,omitempty"`
	NoSolution       looseSwitch `json:"noSolution,omitempty"`
}

// A value of the wrong type counts as the default. It must not make the whole
// settings file count as damaged.
type (
	looseText   string
	looseSwitch bool
)

func (t *looseText) UnmarshalJSON(raw []byte) error {
	var value string
	if json.Unmarshal(raw, &value) == nil {
		*t = looseText(value)
	}
	return nil
}

func (b *looseSwitch) UnmarshalJSON(raw []byte) error {
	*b = string(raw) == "true"
	return nil
}

const maxAuthor = 200 // letters

type license struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// licenseChoices returns the licenses of the H5P form for metadata, without
// "undisclosed", which is what no choice means. The names are those of the
// form, translated if there is a text for them.
func licenseChoices(texts map[string]string) []license {
	raw, _ := json.Marshal(labels(semantics.Metadata, texts))
	type option struct {
		Value, Label string
		Options      []license
	}
	var form []struct {
		Name    string
		Options []option
	}
	// Other fields of the form have other shapes, which is no matter here.
	json.Unmarshal(raw, &form)
	var found []license
	for _, f := range form {
		if f.Name != "license" {
			continue
		}
		for _, o := range f.Options {
			if o.Value != "" && o.Value != "U" {
				found = append(found, license{o.Value, o.Label})
			}
			found = append(found, o.Options...)
		}
	}
	return found
}

// languages returns the languages that any content type has.
func (s *Server) languages() []string {
	var all []string
	for _, name := range s.types.Newest().Names() {
		all = append(all, s.types[name].Languages()...)
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// preferences returns what is stored now, also if another window has changed
// it. Unknown values are left out. s.mu must not be held.
func (s *Server) preferences() preferences {
	s.mu.RLock()
	p, file := s.settings.preferences, s.SettingsFile
	s.mu.RUnlock()
	if file != "" {
		unlock := lockToRead(file)
		if all, err := readSettings(file); err == nil {
			p = all.preferences
		}
		unlock()
	}
	if p.ExerciseLanguage != "" && !slices.Contains(s.languages(), string(p.ExerciseLanguage)) {
		p.ExerciseLanguage = ""
	}
	if !slices.ContainsFunc(licenseChoices(nil), func(l license) bool { return l.Value == string(p.License) }) {
		p.License = ""
	}
	p.Author = looseText(strings.TrimSpace(string(p.Author)))
	if utf8.RuneCountInString(string(p.Author)) > maxAuthor {
		p.Author = looseText([]rune(string(p.Author))[:maxAuthor])
	}
	return p
}

// language returns the language of a new exercise whose text is in wanted. The
// preference counts if the type does not have that one.
func (p preferences) language(lib *h5p.Library, wanted string) string {
	for _, language := range []string{wanted, string(p.ExerciseLanguage)} {
		if slices.Contains(lib.Languages(), language) {
			return language
		}
	}
	return "en"
}

func (p preferences) buttons() h5p.Buttons {
	return h5p.Buttons{NoRetry: bool(p.NoRetry), NoSolution: bool(p.NoSolution)}
}

// prefer gives a new exercise of type lib what the user prefers: author,
// license and buttons.
func (s *Server) prefer(pkg *h5p.Package, lib *h5p.Library, p preferences) error {
	metadata := map[string]any{}
	if p.Author != "" {
		metadata["authors"] = []map[string]string{{"name": string(p.Author), "role": "Author"}}
	}
	if p.License != "" {
		metadata["license"] = string(p.License)
		if strings.HasPrefix(string(p.License), "CC BY") {
			metadata["licenseVersion"] = "4.0"
		}
	}
	if len(metadata) > 0 {
		raw, err := json.Marshal(metadata)
		if err == nil {
			err = pkg.SetMetadata(raw)
		}
		if err != nil {
			return err
		}
	}
	return switchOff(pkg, p.buttons(), lib, s.types)
}

// switchOff switches the buttons off in the content of pkg.
func switchOff(pkg *h5p.Package, buttons h5p.Buttons, lib *h5p.Library, libs h5p.Libraries) error {
	content, err := buttons.Off(pkg.Content(), lib, libs)
	if err != nil || string(content) == string(pkg.Content()) {
		return err
	}
	return pkg.SetContent(content)
}

func (s *Server) writePreferences(w http.ResponseWriter) {
	p := s.preferences()
	s.mu.RLock()
	texts := lang.Get(s.language).H5P
	s.mu.RUnlock()
	reply(w, map[string]any{
		"language": p.ExerciseLanguage, "author": p.Author, "license": p.License,
		"retry": !bool(p.NoRetry), "solution": !bool(p.NoSolution),
		"licenses": licenseChoices(texts),
	})
}

func (s *Server) getPreferences(w http.ResponseWriter, r *http.Request) { s.writePreferences(w) }

// setPreferences changes only what the request names, so that another window
// keeps the rest.
func (s *Server) setPreferences(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Language, Author, License *string
		Retry, Solution           *bool
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if l := body.Language; l != nil && *l != "" && !slices.Contains(s.languages(), *l) {
		fail(w, http.StatusNotFound, errors.New("unknown language"))
		return
	}
	if l := body.License; l != nil && *l != "" && !slices.ContainsFunc(licenseChoices(nil), func(c license) bool { return c.Value == *l }) {
		fail(w, http.StatusNotFound, errors.New("unknown license"))
		return
	}
	s.mu.Lock()
	err := s.saveSettings(func(all *settings) error {
		if body.Language != nil {
			all.ExerciseLanguage = looseText(*body.Language)
		}
		if body.Author != nil {
			all.Author = looseText(strings.TrimSpace(*body.Author))
		}
		if body.License != nil {
			all.License = looseText(*body.License)
		}
		if body.Retry != nil {
			all.NoRetry = looseSwitch(!*body.Retry)
		}
		if body.Solution != nil {
			all.NoSolution = looseSwitch(!*body.Solution)
		}
		return nil
	})
	s.mu.Unlock()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.writePreferences(w)
}

// resetPreferences sets the preferences, the language of the program and the
// protocol back. Accounts, material, designs, files and the folder stay.
func (s *Server) resetPreferences(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	err := s.saveSettings(func(all *settings) error {
		all.preferences, all.Language, all.Protocol = preferences{}, "", false
		return nil
	})
	s.mu.Unlock()
	if err == nil {
		err = s.openProtocol(false)
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, map[string]any{})
}
