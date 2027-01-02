package app

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io/fs"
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
//
// A draft belongs to one window for as long as that has it open. Others neither
// list, open nor remove it.
type draft struct {
	id      string // name of its folder, empty: none yet
	file    string // name of the file in it
	content []byte // as it was kept
	lease   func() // gives the draft up to other windows
	timer   *time.Timer
}

const draftDelay = 2 * time.Second

// draftLock is the file in the folder of a draft that its window locks.
const draftLock = "active"

var errDraftOpen = errors.New("this exercise is open in another window")

// lockDraft takes the draft in folder for this window and returns how to give it
// up. On a disk without locks it goes on without.
func lockDraft(folder string) (func(), error) {
	unlock, err := tryLockFile(filepath.Join(folder, draftLock))
	if errors.Is(err, errLocked) {
		return nil, errDraftOpen
	}
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Print("draft: ", err)
		}
		return func() {}, nil
	}
	return unlock, nil
}

// dropDraft gives up the draft of this window, which stays on the disk. It needs
// the write lock.
func (s *Server) dropDraft() {
	if s.draft.timer != nil {
		s.draft.timer.Stop()
	}
	if s.draft.lease != nil {
		s.draft.lease()
	}
	s.draft = draft{}
}

// checkpointExists reports whether the draft is still on the disk. Somebody may
// have removed it.
func checkpointExists(folder, name string) bool {
	info, err := os.Lstat(filepath.Join(folder, name))
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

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
	if s.draft.id != "" && bytes.Equal(content, s.draft.content) && checkpointExists(filepath.Join(folder, s.draft.id), s.draft.file) {
		return true
	}
	id := s.draft.id
	if id == "" {
		id = strings.ToLower(rand.Text()[:16])
	}
	own := filepath.Join(folder, id)
	err := os.MkdirAll(own, 0o700)
	if err == nil {
		// Without its file, the folder was removed and the lock with it.
		if _, gone := os.Lstat(filepath.Join(own, draftLock)); s.draft.lease == nil || gone != nil {
			if s.draft.lease != nil {
				s.draft.lease()
			}
			s.draft.lease, err = lockDraft(own)
		}
	}
	if err == nil {
		err = s.pkg.Copy(filepath.Join(own, name))
	}
	if err != nil {
		log.Print("draft: ", err)
		if s.draft.id == "" && s.draft.lease != nil {
			discardDraft(own, s.draft.lease) // nothing is in it
			s.draft.lease = nil
		}
		return false
	}
	s.draft.id, s.draft.file, s.draft.content = id, name, content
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

// drafts returns the files of the drafts that this window can open, the newest
// first. It must be called without the lock.
func (s *Server) drafts() []string {
	folder := s.draftFolder()
	if folder == "" {
		return nil
	}
	s.mu.RLock()
	held := s.draft.id
	s.mu.RUnlock()
	entries, _ := os.ReadDir(folder)
	changed := map[string]time.Time{}
	var files []string
	for _, entry := range entries {
		own := filepath.Join(folder, entry.Name())
		members := draftFiles(own)
		// A folder without a file may just be made by another window.
		if len(members) == 0 || entry.Name() != held && !availableDraft(own) {
			continue
		}
		for _, file := range members {
			if info, err := os.Stat(file); err == nil {
				changed[file] = info.ModTime()
				files = append(files, file)
			}
		}
	}
	slices.SortFunc(files, func(a, b string) int { return changed[b].Compare(changed[a]) })
	return files
}

// availableDraft reports whether no other window has the draft. It keeps no lock.
func availableDraft(folder string) bool {
	unlock, err := lockDraft(folder)
	if err != nil {
		return false
	}
	unlock()
	return true
}

func (s *Server) openDraft(file string) error {
	id := filepath.Base(filepath.Dir(file))
	s.mu.RLock()
	open := s.draft.id == id && s.pkg != nil && s.pkg.Path() == ""
	s.mu.RUnlock()
	if open {
		return nil // go on with it
	}
	// The list may be old. Take the draft before reading it.
	lease, err := lockDraft(filepath.Dir(file))
	if err != nil {
		return err
	}
	defer func() {
		if lease != nil {
			lease()
		}
	}()
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	pkg, err := h5p.Read("", raw)
	if err != nil {
		return err
	}
	kept := draft{id: id, file: filepath.Base(file), content: append([]byte(fileName(pkg)+"\n"), pkg.Content()...), lease: lease}
	if err := s.useKept(pkg, kept); err != nil {
		return err
	}
	lease = nil // the server has it now
	return nil
}

// removeDraft needs the write lock.
func (s *Server) removeDraft(id string) error {
	folder := s.draftFolder()
	if folder == "" || id == "" || filepath.Base(id) != id || strings.HasPrefix(id, ".") {
		return errors.New("unknown draft")
	}
	own := filepath.Join(folder, id)
	var unlock func()
	if id == s.draft.id && s.draft.lease != nil {
		unlock, s.draft.lease = s.draft.lease, nil
	} else {
		var err error
		if unlock, err = lockDraft(own); err != nil {
			return err
		}
	}
	return discardDraft(own, unlock)
}

// discardDraft removes the folder of a locked draft and unlocks it. Windows
// cannot remove the open lock file, so that goes last: the draft is gone by then,
// and a window that takes the lock now finds nothing to read.
func discardDraft(folder string, unlock func()) error {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	for _, entry := range entries {
		if entry.Name() != draftLock {
			err = errors.Join(err, os.RemoveAll(filepath.Join(folder, entry.Name())))
		}
	}
	unlock()
	if err == nil {
		// Where this fails, an empty folder stays, which is not listed.
		os.Remove(filepath.Join(folder, draftLock))
		os.Remove(folder)
	}
	return err
}
