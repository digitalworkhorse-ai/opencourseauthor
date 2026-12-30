package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/digitalworkhorse-ai/opencourseauthor/lang"
)

// settings are kept between starts.
type settings struct {
	Language string `json:"language,omitempty"` // empty: as on the computer
	AI       string `json:"ai,omitempty"`       // connected provider
	Toured   bool   `json:"toured,omitempty"`   // the introduction was shown
	Protocol bool   `json:"protocol,omitempty"` // write down what happens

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
}

// made is what became of a document.
type made struct {
	Stamp   string `json:"stamp"` // size and time of the document
	File    string `json:"file,omitempty"`
	Problem string `json:"problem,omitempty"`
}

func (s *Server) loadSettings() {
	if raw, err := os.ReadFile(s.SettingsFile); err == nil {
		json.Unmarshal(raw, &s.settings) // damaged settings are no reason to fail
	}
}

// saveSettings needs the write lock.
func (s *Server) saveSettings() error {
	if s.SettingsFile == "" {
		return nil
	}
	raw, err := json.MarshalIndent(s.settings, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.SettingsFile), 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.SettingsFile, raw, 0o600)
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
	s.settings.Language = body.Language
	err := s.saveSettings()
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
			return errors.New("the main content type is missing in this file")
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
