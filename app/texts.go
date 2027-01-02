package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/digitalworkhorse-ai/opencourseauthor/lang"
)

// settings are kept between starts.
type settings struct {
	Language    string `json:"language,omitempty"` // empty: as on the computer
	AI          string `json:"ai,omitempty"`       // connected provider
	Toured      bool   `json:"toured,omitempty"`   // the introduction was shown
	Protocol    bool   `json:"protocol,omitempty"` // write down what happens
	preferences        // for new exercises, see preferences.go

	Material []collection `json:"material,omitempty"`
	Recent   []string     `json:"recent,omitempty"` // paths of the last files, the newest first
	Folder   folder       `json:"-"`                // has its own file, see folder.go
}

// folder is where the assistant makes an exercise from every document.
type folder struct {
	Path   string          `json:"path"`
	On     bool            `json:"on"`
	Kind   string          `json:"kind"`   // content type, empty: as it fits
	Task   string          `json:"task"`   // what the user wishes for every exercise
	Format string          `json:"format"` // see folderEndings
	Limit  int             `json:"limit"`  // documents in one month
	Month  string          `json:"month"`
	Count  int             `json:"count"` // documents in Month
	Done   map[string]made `json:"done"`  // by the name of the document
	// Only names the documents of a job that happens once: nothing else is
	// made, and the folder is switched off when they are done.
	Only []string `json:"only,omitempty"`
}

// made is what became of a document.
type made struct {
	Stamp   string `json:"stamp"` // size and time of the document
	File    string `json:"file,omitempty"`
	Problem string `json:"problem,omitempty"`
	Missing string `json:"missing,omitempty"` // why the exercise lacks a picture
}

func (s *Server) loadSettings() {
	defer lockToRead(s.SettingsFile)()
	if raw, err := os.ReadFile(s.SettingsFile); err == nil {
		json.Unmarshal(raw, &s.settings) // damaged settings are no reason to fail
	}
}

var errDamagedSettings = errors.New("settings: damaged")

func readSettings(file string) (settings, error) {
	var all settings
	raw, err := os.ReadFile(file)
	if err != nil {
		return all, err
	}
	if err := json.Unmarshal(raw, &all); err != nil {
		return settings{}, fmt.Errorf("%w: %v", errDamagedSettings, err)
	}
	return all, nil
}

// saveSettings makes a change to the settings and needs the write lock. Every
// window of the program writes the same file, so the change is made to what is
// in the file now. If it cannot be saved, nothing changes.
func (s *Server) saveSettings(change func(all *settings) error) error {
	all := s.settings
	all.Material = slices.Clone(all.Material)
	file := s.SettingsFile
	if file != "" {
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return err
		}
		unlock, err := lockFile(file + ".lock")
		if errors.Is(err, errLocked) {
			return err
		}
		if err == nil {
			defer unlock()
		} else {
			log.Print("settings: ", err) // this disk has no locks
		}
		stored, err := readSettings(file)
		switch {
		case err == nil:
			all = stored
		case errors.Is(err, errDamagedSettings):
			log.Print(err)
			if err := setAside(file); err != nil {
				return err
			}
		case !errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("the settings could not be read: %w", err)
		}
	}
	all.Folder = s.settings.Folder // not in this file
	if err := change(&all); err != nil {
		return err
	}
	if file != "" {
		raw, err := json.MarshalIndent(all, "", "  ")
		if err != nil {
			return err
		}
		if err := writeWhole(file, raw, 0o600); err != nil {
			return err
		}
	}
	s.settings = all
	return nil
}

// Texts returns the texts in the language of the program.
func (s *Server) Texts() *lang.Texts {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return lang.Get(s.language)
}

// texts returns all texts for the page. The page knows the languages of the
// computer and sends them.
func (s *Server) texts(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.system = strings.Split(r.URL.Query().Get("system"), ",")
	s.language = lang.Pick(append([]string{s.settings.Language}, s.system...)...)
	language, chosen, toured := s.language, s.settings.Language, s.settings.Toured
	s.mu.Unlock()
	if s.LanguageChanged != nil {
		s.LanguageChanged()
	}
	reply(w, map[string]any{"language": language, "chosen": chosen, "toured": toured, "protocol": s.ProtocolOn(), "languages": lang.All(), "texts": lang.Get(language)})
}

func (s *Server) setLanguage(w http.ResponseWriter, r *http.Request) {
	var body struct{ Language string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if body.Language != "" && lang.Get(body.Language) == nil {
		fail(w, http.StatusNotFound, errors.New("unknown language"))
		return
	}
	s.mu.Lock()
	err := s.saveSettings(func(all *settings) error {
		all.Language = body.Language
		return nil
	})
	s.mu.Unlock()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, map[string]any{})
}

// translate changes the language of the exercise.
func (s *Server) translate(w http.ResponseWriter, r *http.Request) {
	change(s, w, r, func(body struct{ Language string }) error {
		main := s.mainLibrary()
		if main == nil {
			return said(errNoMainType, lang.Get(s.language)) // the lock is taken
		}
		return s.pkg.Translate(body.Language, main, s.libs)
	})
}

// labels translates the texts of the H5P core. They are part of the PHP files
// there, not of the translations that come with the H5P editor.
func labels(raw json.RawMessage, texts map[string]string) any {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return raw
	}
	return translateLabels(value, texts)
}

func translateLabels(value any, texts map[string]string) any {
	switch v := value.(type) {
	case map[string]any:
		for key, inner := range v {
			if key != "value" && key != "name" && key != "type" && key != "default" {
				v[key] = translateLabels(inner, texts)
			}
		}
	case []any:
		for i := range v {
			v[i] = translateLabels(v[i], texts)
		}
	case string:
		if text, ok := texts[v]; ok {
			return text
		}
	}
	return value
}
