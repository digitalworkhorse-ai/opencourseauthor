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
	if main == nil || lib == nil || !slices.Contains(main.Parts(), body.Library) {
		fail(w, http.StatusNotFound, errors.New("unknown content type"))
		return
	}
	params, err := lib.Defaults(s.pkg.Language(main, s.libs))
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
	file, err := s.AskVideo()
	if err != nil || file == "" {
		return "", nil, err
	}
	ending = strings.ToLower(filepath.Ext(file))
	if !slices.Contains(uploadTypes["video"], ending) {
		return "", nil, errors.New("this kind of file does not fit here: " + ending)
	}
	info, err := os.Stat(file)
	if err != nil {
		return "", nil, err
	}
	if info.Size() > maxUpload {
		return "", nil, fmt.Errorf("the video is larger than %d GB", maxUpload>>30)
	}
	data, err = os.ReadFile(file)
	return ending, data, err
}

// videoPart returns the exercise with this number in an interactive video.
func (s *Server) videoPart(number string) (*h5p.Library, []byte) {
	var content struct {
		InteractiveVideo struct {
			Assets struct {
				Interactions []struct {
					Action struct {
						Library string          `json:"library"`
						Params  json.RawMessage `json:"params"`
					} `json:"action"`
				} `json:"interactions"`
			} `json:"assets"`
		} `json:"interactiveVideo"`
	}
	i, err := strconv.Atoi(number)
	if err != nil || json.Unmarshal(s.pkg.Content(), &content) != nil {
		return nil, nil
	}
	all := content.InteractiveVideo.Assets.Interactions
	if i < 0 || i >= len(all) {
		return nil, nil
	}
	return s.libs[all[i].Action.Library], all[i].Action.Params
}

// markFresh is called when the page has filled in an example. Nothing in it
// is from the user yet, so nobody has to be asked before it goes away.
func (s *Server) markFresh(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pkg != nil && s.pkg.Path() == "" {
		s.fresh = s.pkg.Content()
	}
	reply(w, map[string]any{})
}

// toured remembers that the introduction was shown.
func (s *Server) toured(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings.Toured = true
	if err := s.saveSettings(); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, map[string]any{})
}
