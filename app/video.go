package app

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

//go:embed example
var exampleFiles embed.FS

// newPart returns an empty exercise for the inside of the open one.
func (s *Server) newPart(w http.ResponseWriter, r *http.Request) {
	var body struct{ Library string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.pkg == nil {
		fail(w, http.StatusConflict, errNoPackage)
		return
	}
	main, lib := s.mainLibrary(), s.libs[body.Library]
	if main == nil || lib == nil || !slices.Contains(s.inner(main), body.Library) {
		fail(w, http.StatusNotFound, errors.New("unknown content type"))
		return
	}
	params, err := lib.Defaults(s.pkg.Language(main, s.libs))
	if err == nil {
		params, err = s.buttons.Off(params, lib, s.libs)
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	reply(w, map[string]any{"library": body.Library, "params": params})
}

// addVideo adds a video that the user picks, or the one for the example. The
// path comes from the dialog and never from the page.
func (s *Server) addVideo(w http.ResponseWriter, r *http.Request) {
	var body struct{ Example bool }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body)
	ending, data, err := ".mp4", []byte(nil), error(nil)
	if body.Example {
		data, err = exampleFiles.ReadFile("example/water.mp4")
	} else {
		ending, data, err = s.pickVideo()
	}
	var result map[string]any
	if err == nil && data != nil {
		result, err = s.addMedia("video", ending, data)
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	if result == nil {
		result = map[string]any{} // cancelled
	}
	reply(w, result)
}

func (s *Server) pickVideo() (ending string, data []byte, err error) {
	if s.AskVideo == nil {
		return "", nil, errors.New("videos can only be picked in the window")
	}
	return readPicked("video", s.AskVideo)
}

// readPicked returns no data if the user cancels.
func readPicked(kind string, ask func() (string, error)) (ending string, data []byte, err error) {
	file, err := ask()
	if err != nil || file == "" {
		return "", nil, err
	}
	return readMedia(kind, file)
}

func readMedia(kind, file string) (ending string, data []byte, err error) {
	ending = strings.ToLower(filepath.Ext(file))
	if !slices.Contains(uploadTypes[kind], ending) {
		return "", nil, errors.New("this kind of file does not fit here: " + ending)
	}
	info, err := os.Stat(file)
	if err != nil {
		return "", nil, err
	}
	if info.Size() > maxUpload {
		return "", nil, fmt.Errorf("the file is larger than %d GB", maxUpload>>30)
	}
	data, err = os.ReadFile(file)
	return ending, data, err
}

// partAt returns the exercise at a place in the content, such as
// "questions/2" in a quiz.
func (s *Server) partAt(place string) (*h5p.Library, []byte) {
	raw := json.RawMessage(s.pkg.Content())
	for _, step := range strings.Split(place, "/") {
		var object map[string]json.RawMessage
		var list []json.RawMessage
		if json.Unmarshal(raw, &object) == nil {
			raw = object[step]
		} else if i, err := strconv.Atoi(step); err == nil && json.Unmarshal(raw, &list) == nil && i >= 0 && i < len(list) {
			raw = list[i]
		} else {
			return nil, nil
		}
	}
	var part struct {
		Library string          `json:"library"`
		Params  json.RawMessage `json:"params"`
	}
	if json.Unmarshal(raw, &part) != nil {
		return nil, nil
	}
	return s.libs[part.Library], part.Params
}

// parts returns the types that can be put into an exercise. The chapters of a
// book are pages, so what fits on a page counts too.
func (s *Server) parts(main *h5p.Library) []string {
	names := main.Parts()
	if main.MachineName == "H5P.InteractiveBook" {
		for _, name := range names {
			if page := s.libs[name]; page != nil && page.MachineName == "H5P.Column" {
				names = append(names, page.Parts()...)
			}
		}
	}
	return names
}

// inner returns the types in an exercise at any depth.
func (s *Server) inner(main *h5p.Library) []string {
	names := []string{}
	for next := []*h5p.Library{main}; len(next) > 0; next = next[1:] {
		for _, name := range s.parts(next[0]) {
			if lib := s.libs[name]; lib != nil && !slices.Contains(names, name) {
				names, next = append(names, name), append(next, lib)
			}
		}
	}
	return names
}

func (s *Server) markStart() {
	s.history = h5p.History{}
	start := s.pkg.Revision()
	s.fresh = &start
}

// markFresh is called when the page has filled in an example. Nothing in it
// is from the user yet, so nobody has to be asked before it goes away.
func (s *Server) markFresh(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pkg != nil && s.pkg.Path() == "" {
		// What the page has filled in may have brought buttons with it.
		if main := s.mainLibrary(); main != nil {
			if err := switchOff(s.pkg, s.buttons, main, s.libs); err != nil {
				fail(w, http.StatusUnprocessableEntity, err)
				return
			}
		}
		s.markStart()
	}
	s.writeState(w)
}

// toured remembers that the introduction was shown.
func (s *Server) toured(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.saveSettings(func(all *settings) error {
		all.Toured = true
		return nil
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, map[string]any{})
}
