package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

const maxRecent = 6

// remember puts a file on top of the last ones.
func (s *Server) remember(file string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rememberLocked(file)
}

// rememberLocked needs the write lock.
func (s *Server) rememberLocked(file string) {
	full, err := filepath.Abs(file)
	if !s.Recent || err != nil {
		return
	}
	err = s.saveSettings(func(all *settings) error {
		last := slices.DeleteFunc(slices.Clone(all.Recent), func(other string) bool { return other == full })
		last = slices.Insert(last, 0, full)
		all.Recent = last[:min(len(last), maxRecent)]
		return nil
	})
	if err != nil {
		log.Print("recent: ", err) // the file is open, that is what counts
	}
}

type recentFile struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Folder string `json:"folder"`
	Draft  bool   `json:"draft"` // was never saved
}

// recentID stands for a path. The page never knows or sends the path itself.
func recentID(file string) string {
	sum := sha256.Sum256([]byte(file))
	return hex.EncodeToString(sum[:8])
}

// listRecent leaves out files that are gone. They may be on a drive that comes
// back, so they are not forgotten.
func (s *Server) listRecent(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.keepDraft()
	files := slices.Clone(s.settings.Recent)
	s.mu.Unlock()
	out := []recentFile{}
	for _, file := range s.drafts() {
		out = append(out, recentFile{ID: recentID(file), Name: filepath.Base(file), Draft: true})
	}
	for _, file := range files {
		if info, err := os.Stat(file); s.Recent && err == nil && !info.IsDir() {
			out = append(out, recentFile{ID: recentID(file), Name: filepath.Base(file), Folder: filepath.Base(filepath.Dir(file))})
		}
	}
	reply(w, map[string]any{"files": out})
}

// openRecent opens one of the last files or drafts. It can also remove a draft
// and forget the files, which stay where they are.
func (s *Server) openRecent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID     string `json:"id"`
		Forget bool   `json:"forget"`
		Remove bool   `json:"remove"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if body.Forget {
		s.mu.Lock()
		err := s.saveSettings(func(all *settings) error {
			all.Recent = nil
			return nil
		})
		s.mu.Unlock()
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		s.listRecent(w, r)
		return
	}
	drafts := s.drafts()
	if i := slices.IndexFunc(drafts, func(file string) bool { return recentID(file) == body.ID }); i >= 0 {
		s.useDraft(w, r, drafts[i], body.Remove)
		return
	}
	s.mu.RLock()
	i := slices.IndexFunc(s.settings.Recent, func(file string) bool { return recentID(file) == body.ID })
	file := ""
	if i >= 0 {
		file = s.settings.Recent[i]
	}
	s.mu.RUnlock()
	if file == "" || body.Remove {
		fail(w, http.StatusNotFound, errors.New("unknown file"))
		return
	}
	if s.MayDiscard != nil && !s.MayDiscard() {
		s.cancelled(w)
		return
	}
	if err := s.Open(file); err != nil {
		fail(w, http.StatusUnprocessableEntity, s.Said(err))
		return
	}
	s.state(w, r)
}

func (s *Server) useDraft(w http.ResponseWriter, r *http.Request, file string, remove bool) {
	var err error
	switch {
	case remove:
		id := filepath.Base(filepath.Dir(file))
		s.mu.Lock()
		open := s.draft.id == id
		if open {
			s.pkg.Close()
			s.pkg, s.fresh, s.editing = nil, nil, false
			s.unpacked.clear()
		}
		err = s.removeDraft(id)
		if open {
			s.dropDraft()
		}
		s.mu.Unlock()
	case s.MayDiscard != nil && !s.MayDiscard():
		s.cancelled(w)
		return
	default:
		err = s.openDraft(file)
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.state(w, r)
}

// dropped adds a file that was dragged into the window. The browser gives its
// content to the page, but never says where it is.
func (s *Server) dropped(w http.ResponseWriter, r *http.Request) {
	ending := strings.ToLower(path.Ext(r.URL.Query().Get("name")))
	kind := ""
	for _, one := range []string{"image", "audio", "video"} {
		if kind == "" && slices.Contains(uploadTypes[one], ending) {
			kind = one
		}
	}
	if kind == "" {
		fail(w, http.StatusUnsupportedMediaType, errors.New("this kind of file does not fit here: "+ending))
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.addMedia(kind, ending, data)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	reply(w, result)
}

// droppedPackage opens a .h5p file that was dragged into the window. Nobody
// knows where it is, so saving asks for a place.
func (s *Server) droppedPackage(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	pkg, err := h5p.Read(path.Base(r.URL.Query().Get("name")), data)
	if err == nil && s.MayDiscard != nil && !s.MayDiscard() {
		pkg.Close()
		s.cancelled(w)
		return
	}
	if err == nil {
		if err = s.use(pkg); err == nil {
			s.mu.Lock()
			s.fresh = nil // it is not empty
			s.mu.Unlock()
		}
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.state(w, r)
}

// pickMedia adds pictures or recordings that the user picks.
func (s *Server) pickMedia(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind string
		Many bool
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body)
	if body.Kind != "image" && body.Kind != "audio" {
		fail(w, http.StatusBadRequest, errors.New("unknown kind of file"))
		return
	}
	if s.AskMedia == nil {
		fail(w, http.StatusNotImplemented, errors.New("files can only be picked in the window"))
		return
	}
	files, err := s.AskMedia(body.Kind, body.Many)
	out := []map[string]any{} // empty: cancelled
	for _, file := range files {
		var ending string
		var data []byte
		var one map[string]any
		if ending, data, err = readMedia(body.Kind, file); err == nil {
			one, err = s.addMedia(body.Kind, ending, data)
		}
		if err != nil {
			break
		}
		out = append(out, one)
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	reply(w, map[string]any{"files": out})
}
