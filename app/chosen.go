//go:build !js

// A folder with teaching material that the user chooses to get exercises from
// it: one from all documents together, or one from each, see folder.go. It is
// only read and does not become a part of My material.

package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
	"github.com/digitalworkhorse-ai/opencourseauthor/material"
)

// chosen is the folder that the user chose last. The page knows it and its
// documents by ids, never by paths.
type chosen struct {
	mu     sync.Mutex
	id     string
	path   string
	found  []chosenDocument
	others []string // paths of files that cannot be used
	media  int      // pictures and videos
	cut    bool     // not everything is listed
}

type chosenDocument struct {
	id   string
	name string // with the folders in between, as the user and the assistant see it
	top  bool   // not in a subfolder
	file material.File
}

// selection names documents of the chosen folder.
type selection struct {
	Folder string   // id of the folder, empty: My material
	Files  []string // ids of documents
}

var (
	errChosenGone = errors.New("chosenGone")
	errNoneChosen = errors.New("no document is selected")
)

func failChosen(w http.ResponseWriter, err error) {
	if !errors.Is(err, errChosenGone) {
		fail(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	json.NewEncoder(w).Encode(map[string]string{"reason": errChosenGone.Error(), "message": err.Error()})
}

// shownName names a file inside the chosen folder.
func shownName(root, path string) string {
	inside, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.Base(path)
	}
	return strings.ReplaceAll(filepath.ToSlash(inside), "/", " › ")
}

// chooseFolder asks for a folder with the dialog of the system and lists it.
func (s *Server) chooseFolder(w http.ResponseWriter, r *http.Request) {
	if s.AskMaterial == nil {
		fail(w, http.StatusNotImplemented, errors.New("folders can only be picked in the window"))
		return
	}
	paths, err := s.AskMaterial(true)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if len(paths) == 0 { // cancelled
		reply(w, map[string]any{"id": ""})
		return
	}
	found, err := material.Scan(paths[0])
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	root := found.Path
	c := &s.assistant.chosen
	c.mu.Lock()
	defer c.mu.Unlock()
	c.id, c.path, c.found, c.others, c.media, c.cut = strings.ToLower(rand.Text()[:10]), root, nil, nil, 0, found.Cut
	for _, file := range found.Files {
		switch {
		case file.Kind != material.Document:
			c.media++
		case len(c.found) == maxDocuments:
			c.cut = true
		default:
			c.found = append(c.found, chosenDocument{strconv.Itoa(len(c.found)), shownName(root, file.Path), filepath.Dir(file.Path) == filepath.Clean(root), file})
		}
	}
	for _, path := range found.Others {
		// Exercises that were made here before are not material.
		inside := strings.HasPrefix(path, filepath.Join(root, folderOutput)+string(filepath.Separator))
		if !inside || !slices.Contains([]string{".h5p", ".zip", ".html"}, strings.ToLower(filepath.Ext(path))) {
			c.others = append(c.others, path)
		}
	}
	reply(w, map[string]any{"id": c.id, "name": filepath.Base(root)})
}

// readFolder reads the documents of the chosen folder and tells which of them
// have text.
func (s *Server) readFolder(w http.ResponseWriter, r *http.Request) {
	var body selection
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body)
	c := &s.assistant.chosen
	c.mu.Lock()
	id, root, found, others, media, cut := c.id, c.path, c.found, c.others, c.media, c.cut
	c.mu.Unlock()
	if body.Folder == "" || body.Folder != id {
		failChosen(w, errChosenGone)
		return
	}
	type document struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	type unreadable struct {
		Name string `json:"name"`
		Why  string `json:"why"` // noText, broken or type
	}
	documents, rest := []document{}, []unreadable{}
	for _, one := range found {
		if r.Context().Err() != nil {
			return // the page does not wait any more
		}
		switch _, err := s.materials.reader.Pages(one.file); {
		case err == nil:
			documents = append(documents, document{one.id, one.name})
		case errors.Is(err, material.ErrNoText):
			rest = append(rest, unreadable{one.name, "noText"})
		default:
			rest = append(rest, unreadable{one.name, "broken"})
		}
	}
	for _, path := range others {
		rest = append(rest, unreadable{shownName(root, path), "type"})
	}
	reply(w, map[string]any{"documents": documents, "unreadable": rest, "media": media, "cut": cut})
}

// selected returns the documents that the ids name, in the order of the folder,
// as they are now.
func (s *Server) selected(sel selection) (root string, list []chosenDocument, err error) {
	c := &s.assistant.chosen
	c.mu.Lock()
	defer c.mu.Unlock()
	if sel.Folder != c.id || c.id == "" {
		return "", nil, errChosenGone
	}
	wanted := map[string]bool{}
	for _, id := range sel.Files {
		wanted[id] = true
	}
	for _, one := range c.found {
		if !wanted[one.id] {
			continue
		}
		delete(wanted, one.id)
		info, err := os.Lstat(one.file.Path)
		if err != nil || !h5p.IsRegular(one.file.Path, info.Mode()) {
			return "", nil, errChosenGone
		}
		one.file.Size, one.file.Modified = info.Size(), info.ModTime()
		list = append(list, one)
	}
	if len(wanted) > 0 {
		return "", nil, errChosenGone
	}
	if len(list) == 0 {
		return "", nil, errNoneChosen
	}
	return c.path, list, nil
}

// chosenMaterial reads the selected documents and shares the room for material
// fairly between them. partly and left name those that do not fit.
func (s *Server) chosenMaterial(ctx context.Context, sel selection) (u used, names, partly, left []string, err error) {
	_, list, err := s.selected(sel)
	if err != nil {
		return u, nil, nil, nil, err
	}
	documents := make([][]material.Passage, len(list))
	for i, one := range list {
		if err := ctx.Err(); err != nil {
			return u, nil, nil, nil, err
		}
		pages, err := s.materials.reader.Pages(one.file)
		if err != nil {
			return u, nil, nil, nil, errChosenGone
		}
		for _, page := range pages {
			documents[i] = append(documents[i], material.Split(one.name, page)...)
		}
	}
	passages, part, out := material.Share(documents, maxMaterial)
	u = used{passages: passages, count: len(list) - len(out)}
	partly, left = []string{}, []string{}
	for i, one := range list {
		if slices.Contains(part, i) {
			partly = append(partly, one.name)
		}
		if slices.Contains(out, i) {
			left = append(left, one.name)
		} else {
			names = append(names, one.name)
		}
	}
	return u, names, partly, left, nil
}

// requestMaterial returns the material and the task of a request to the
// assistant: from a chosen folder, or else from My material.
func (s *Server) requestMaterial(ctx context.Context, sel selection, task string) (used, string, error) {
	if sel.Folder == "" {
		return s.readMaterial(ctx), task, nil
	}
	u, names, _, _, err := s.chosenMaterial(ctx, sel)
	if err != nil {
		return used{}, "", err
	}
	return u, chosenTask(task, names), nil
}

// chosenTask is what the assistant is asked for one exercise from a folder.
func chosenTask(description string, names []string) string {
	task := "Make one exercise from the documents in the MATERIAL. Use content from every one of these documents:\n- " + strings.Join(names, "\n- ") +
		"\nThe title, the plan, the exercise and the note are in the language of the documents, and language is that language."
	if description = strings.TrimSpace(description); description != "" {
		task += "\nThe user describes the exercise like this. It counts more, also if it asks for another language:\n" + description
	}
	return task
}

// checkChosen tells what would happen with the selected documents, before
// anything is sent.
func (s *Server) checkChosen(w http.ResponseWriter, r *http.Request) {
	var body selection
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body)
	_, _, partly, left, err := s.chosenMaterial(r.Context(), body)
	if err != nil {
		failChosen(w, err)
		return
	}
	root, list, err := s.selected(body)
	if err != nil {
		failChosen(w, err)
		return
	}
	// One for each document: the folder machine only looks at the top.
	each := 0
	for _, one := range list {
		if one.top {
			each++
		}
	}
	f := s.folder()
	limit := f.Limit
	if limit == 0 {
		limit = folderLimit
	}
	replaces, watched := "", false
	if f.Path != "" && f.Path != root {
		replaces = filepath.Base(f.Path)
		if replaces == filepath.Base(root) { // tell the two apart
			replaces = filepath.Base(filepath.Dir(f.Path)) + " › " + replaces
		}
	} else if f.Path == root {
		watched = f.On && f.Only == nil
	}
	reply(w, map[string]any{"partly": partly, "left": left, "each": each, "below": len(list) - each,
		"cost": float64(each) * documentCost(s.aiProvider()), "limit": limit, "count": f.Count,
		"replaces": replaces, "watched": watched, "folder": filepath.Base(root), "output": folderOutput})
}

// startChosen sets up the folder to make one exercise from each of the
// selected documents, once.
func (s *Server) startChosen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		selection
		Task string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	root, list, err := s.selected(body.selection)
	if err != nil {
		failChosen(w, err)
		return
	}
	var names []string
	for _, one := range list {
		if one.top {
			names = append(names, filepath.Base(one.file.Path))
		}
	}
	if len(names) == 0 {
		failChosen(w, errNoneChosen)
		return
	}
	if s.aiProvider() == "" {
		fail(w, http.StatusConflict, errors.New("no AI account is connected"))
		return
	}
	s.mu.Lock()
	err = s.changeStored(func(f *folder) {
		if f.Path != root {
			f.Path, f.Done = root, nil
		}
		for _, name := range names {
			delete(f.Done, name) // the user asks for it again
		}
		f.Only, f.On = names, true
		f.Kind, f.Format, f.Task = "", "h5p", strings.TrimSpace(body.Task)
		if f.Limit == 0 {
			f.Limit = folderLimit
		}
	})
	s.mu.Unlock()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	// Whatever it was working on belongs to the settings before.
	s.machine.mu.Lock()
	if s.machine.stop != nil {
		s.machine.stop()
	}
	s.machine.mu.Unlock()
	s.kickFolder()
	reply(w, map[string]any{})
}
