package app

import (
	"bytes"
	"crypto/rand"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

// A new exercise that nobody saved yet is kept as a draft next to the settings,
// each in a folder of its own. The start page lists drafts with the last files.
// Saving the exercise removes its draft.
type draft struct {
	id      string // name of its folder, empty: none yet
	content []byte // as it was kept
	timer   *time.Timer
}

const draftDelay = 2 * time.Second

func (s *Server) draftFolder() string {
	if !s.Recent || s.SettingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.SettingsFile), "drafts")
}

// keepDraft writes the open exercise down if it has no file yet. It needs the
// write lock and reports whether nothing would be lost now.
func (s *Server) keepDraft() bool {
	folder := s.draftFolder()
	if folder == "" || s.pkg == nil || s.pkg.Path() != "" {
		return false
	}
	if s.isFresh() {
		return true
	}
	name := fileName(s.pkg)
	content := append([]byte(name+"\n"), s.pkg.Content()...)
	if s.draft.id != "" && bytes.Equal(content, s.draft.content) {
		return true
	}
	id := s.draft.id
	if id == "" {
		id = strings.ToLower(rand.Text()[:16])
	}
	own := filepath.Join(folder, id)
	err := os.MkdirAll(own, 0o700)
	if err == nil {
		err = s.pkg.Copy(filepath.Join(own, name))
	}
	if err != nil {
		log.Print("draft: ", err)
		return false
	}
	s.draft.id, s.draft.content = id, content
	removeOtherDrafts(own, name) // the title was another one
	return true
}

// removeOtherDrafts keeps the file name in the folder of a draft. A disk without
// case may list it under another spelling, so names are not compared.
func removeOtherDrafts(folder, name string) {
	written, err := os.Stat(filepath.Join(folder, name))
	if err != nil {
		return
	}
	for _, other := range draftFiles(folder) {
		if info, err := os.Stat(other); err == nil && !os.SameFile(written, info) {
			os.Remove(other)
		}
	}
}

// keepSoon waits until nothing changes for a moment. It needs the write lock.
func (s *Server) keepSoon() {
	if s.draftFolder() == "" || s.pkg == nil || s.pkg.Path() != "" {
		return
	}
	if s.draft.timer != nil {
		s.draft.timer.Stop()
	}
	s.draft.timer = time.AfterFunc(draftDelay, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.keepDraft()
	})
}

// draftFiles also finds "X.H5P", the name of a dropped file.
func draftFiles(folder string) []string {
	entries, _ := os.ReadDir(folder)
	var files []string
	for _, entry := range entries {
		if strings.EqualFold(filepath.Ext(entry.Name()), ".h5p") {
			files = append(files, filepath.Join(folder, entry.Name()))
		}
	}
	return files
}

// drafts returns the files of all drafts, the newest first.
func (s *Server) drafts() []string {
	folder := s.draftFolder()
	if folder == "" {
		return nil
	}
	entries, _ := os.ReadDir(folder)
	changed := map[string]time.Time{}
	var files []string
	for _, entry := range entries {
		for _, file := range draftFiles(filepath.Join(folder, entry.Name())) {
			if info, err := os.Stat(file); err == nil {
				changed[file] = info.ModTime()
				files = append(files, file)
			}
		}
	}
	slices.SortFunc(files, func(a, b string) int { return changed[b].Compare(changed[a]) })
	return files
}

func (s *Server) openDraft(file string) error {
	id := filepath.Base(filepath.Dir(file))
	s.mu.RLock()
	open := s.draft.id == id && s.pkg != nil && s.pkg.Path() == ""
	s.mu.RUnlock()
	if open {
		return nil // go on with it
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	pkg, err := h5p.Read("", raw)
	if err != nil {
		return err
	}
	if err := s.use(pkg); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fresh = nil
	s.draft.id, s.draft.content = id, append([]byte(fileName(pkg)+"\n"), pkg.Content()...)
	return nil
}

// removeDraft needs the write lock.
func (s *Server) removeDraft(id string) error {
	folder := s.draftFolder()
	if folder == "" || id == "" || filepath.Base(id) != id || strings.HasPrefix(id, ".") {
		return errors.New("unknown draft")
	}
	return os.RemoveAll(filepath.Join(folder, id))
}
