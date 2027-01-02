//go:build !js

// A folder that works on its own: the assistant makes a finished exercise from
// every document that somebody puts into it, while the program is open.

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
	"github.com/digitalworkhorse-ai/opencourseauthor/material"
)

const (
	folderGuard  = "127.0.0.1:47613"
	folderOutput = "OpenCourseAuthor" // finished exercises, inside the folder
	folderPause  = 30 * time.Second
	folderLimit  = 20 // documents a month, until the user changes it
)

var folderEndings = map[string]string{"h5p": ".h5p", "scorm": ".zip", "scorm2004": ".zip", "page": ".html"}

// machine works on the folder. Only one goroutine does, see WatchFolder.
type machine struct {
	kick chan struct{}
	mu   sync.Mutex
	stop context.CancelFunc // ends the document that it works on
	now  string             // name of that document
	why  string             // what keeps it from going on, a key of texts.ai

	unsaved string // stamp of folder.json when a note could not be saved, needs Server.mu
}

// WatchFolder starts the work. It goes on until the program ends.
func (s *Server) WatchFolder(ctx context.Context) {
	s.machine.kick = make(chan struct{}, 1)
	go func() {
		// Only one window works on the folder. The system frees the address when
		// the program ends, even after a crash.
		for {
			guard, err := net.Listen("tcp", folderGuard)
			if err == nil {
				defer guard.Close()
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(folderPause):
			}
		}
		for {
			s.workFolder(ctx)
			select {
			case <-ctx.Done():
				return
			case <-s.machine.kick:
			case <-time.After(folderPause):
			}
		}
	}()
}

func (s *Server) kickFolder() {
	select {
	case s.machine.kick <- struct{}{}:
	default: // off, or it looks again anyway
	}
}

// The folder has its own file, because the settings are written by every open
// window of the program. Nobody should pay twice for a document.
func (s *Server) folderFile() string {
	if s.SettingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.SettingsFile), "folder.json")
}

// loadFolder and saveFolder need the write lock. After an error of loadFolder,
// folder.json must not be saved.
func (s *Server) loadFolder() error {
	file := s.folderFile()
	if file == "" {
		return nil
	}
	raw, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("the folder settings could not be read: %w", err)
	}
	var f folder
	if err := json.Unmarshal(raw, &f); err != nil {
		log.Print("folder: damaged: ", err)
		return setAside(file)
	}
	// It still says to go on, but lacks the note about a document.
	if info, err := os.Stat(file); err == nil && stamp(info) == s.machine.unsaved {
		f.On = false
	}
	s.settings.Folder = f
	return nil
}

func (s *Server) saveFolder() error {
	file := s.folderFile()
	if file == "" {
		return nil
	}
	raw, err := json.MarshalIndent(s.settings.Folder, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(file), 0o700)
	}
	if err == nil {
		err = writeWhole(file, raw, 0o600)
	}
	return err
}

// changeStored makes a change to folder.json and needs the write lock. Every
// window of the program writes the same file, so it is locked, read again and
// only then changed.
func (s *Server) changeStored(change func(f *folder)) error {
	if file := s.folderFile(); file != "" {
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
			log.Print("folder: ", err) // this disk has no locks
		}
	}
	if err := s.loadFolder(); err != nil {
		return err
	}
	change(&s.settings.Folder)
	return s.saveFolder()
}

func (s *Server) folder() folder {
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	if file := s.folderFile(); file != "" {
		unlock := lockToRead(file)
		err = s.loadFolder()
		unlock()
	}
	f := s.settings.Folder
	if err != nil {
		log.Print("folder: ", err)
		f.On = false // what it makes could not be noted
	}
	f.Done = maps.Clone(f.Done)
	if f.Month != month() {
		f.Count = 0
	}
	return f
}

func month() string { return time.Now().Format("2006-01") }

func stamp(info os.FileInfo) string {
	return fmt.Sprintf("%d %d", info.Size(), info.ModTime().UnixNano())
}

// waiting returns the documents in the folder that nothing was made from yet.
func (f folder) waiting() (list []material.File, stamps []string, err error) {
	entries, err := os.ReadDir(f.Path)
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !h5p.IsRegular(filepath.Join(f.Path, name), entry.Type()) || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") {
			continue
		}
		info, err := entry.Info()
		if err != nil || material.Kind(name) != material.Document {
			continue
		}
		done, noted := f.Done[name]
		// A job makes each of its documents once, also if one changes later.
		if f.Only != nil && (noted || !slices.Contains(f.Only, name)) {
			continue
		}
		if mark := stamp(info); done.Stamp != mark {
			list = append(list, material.File{Path: filepath.Join(f.Path, name), Kind: material.Document, Size: info.Size(), Modified: info.ModTime()})
			stamps = append(stamps, mark)
		}
	}
	return list, stamps, nil
}

// workFolder makes exercises until nothing is left to do.
func (s *Server) workFolder(ctx context.Context) {
	m := &s.machine
	for ctx.Err() == nil {
		f := s.folder()
		if !f.On || f.Path == "" {
			return
		}
		files, stamps, err := f.waiting()
		if err != nil {
			return // the drive may be away, the page says so
		}
		if f.Only != nil && len(files) == 0 {
			s.endJob()
			return
		}
		if f.Count >= f.Limit {
			return
		}
		i := slices.IndexFunc(files, func(file material.File) bool { return time.Since(file.Modified) > 3*time.Second }) // not while it is still copied
		if i < 0 {
			return
		}
		file, name := files[i], filepath.Base(files[i].Path)
		here, stop := context.WithCancel(ctx)
		m.mu.Lock()
		m.now, m.stop = name, stop
		m.mu.Unlock()
		result, missing, asked, err := s.fromDocument(here, f, file)
		stopped := here.Err() != nil
		stop()
		why := ""
		if err != nil {
			if why = ai.Key(err); errors.Is(err, material.ErrNoText) {
				why = "noText"
			}
			log.Print("folder: ", err)
		}
		// These are not the fault of the document. It gets another chance later.
		again := stopped || slices.Contains([]string{"offline", "limit", "badKey", "notConnected", "claudeCodeMissing"}, why)
		m.mu.Lock()
		m.now, m.stop = "", nil
		m.why = ""
		if again && !stopped {
			m.why = why
		}
		m.mu.Unlock()
		s.record("folder", map[string]any{"document": name, "result": result, "problem": why})
		s.mu.Lock()
		err = s.changeStored(func(now *folder) {
			if now.Month != month() {
				now.Month, now.Count = month(), 0
			}
			if asked && !(again && !stopped) {
				now.Count++
			}
			if !again && now.Path == f.Path {
				if now.Done == nil {
					now.Done = map[string]made{}
				}
				now.Done[name] = made{Stamp: stamps[i], File: result, Problem: why, Missing: missing}
			}
		})
		if err != nil {
			// Without a note it would make the same exercise again and again.
			s.settings.Folder.On = false
			if info, err := os.Stat(s.folderFile()); err == nil {
				m.unsaved = stamp(info)
			}
			log.Print("folder: ", err)
		}
		s.mu.Unlock()
		if again {
			return
		}
	}
}

// endJob switches the folder off when all chosen documents are done.
func (s *Server) endJob() {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Another window may have changed the folder, so look at what is stored.
	err := s.changeStored(func(f *folder) {
		if f.Only == nil || !f.On {
			return
		}
		if files, _, err := f.waiting(); err == nil && len(files) == 0 {
			f.On = false
		}
	})
	if err != nil {
		log.Print("folder: ", err) // it has nothing to do anyway
	}
}

// fromDocument makes and saves an exercise from one document. asked says
// whether the provider had any work.
func (s *Server) fromDocument(ctx context.Context, f folder, file material.File) (name, missing string, asked bool, err error) {
	pages, err := s.materials.reader.Pages(file)
	if err != nil {
		return "", "", false, material.ErrNoText
	}
	own := used{}
	base := filepath.Base(file.Path)
	for _, page := range pages {
		own.passages = append(own.passages, material.Split(base, page)...)
	}
	a := &s.assistant
	if err := a.take(ctx); err != nil {
		return "", "", false, err
	}
	defer a.mu.Unlock()
	s.mu.RLock()
	provider := s.settings.AI
	s.mu.RUnlock()
	client, err := a.connected(provider)
	if err != nil {
		return "", "", false, err
	}
	task := "Make an exercise from the document " + base + " in the MATERIAL, in the language of the document."
	if f.Task != "" {
		task += "\n" + f.Task
	}
	libraries, kinds := s.kinds(own)
	if libraries[f.Kind] != "" {
		kinds = slices.DeleteFunc(kinds, func(k ai.Kind) bool { return k.Name != f.Kind })
	}
	choice, err := ai.Choose(ctx, recordedAI{client, s}, task, own.text(task, ""), kinds)
	if err != nil {
		return "", "", true, err
	}
	pkg, missing, err := s.make(ctx, client, s.types[libraries[choice.Kind]], choice, withPlan(task, choice.Points), own)
	if err != nil {
		return "", "", true, err
	}
	defer pkg.Close()
	name, err = s.finish(pkg, filepath.Join(f.Path, folderOutput), f.Format)
	return name, missing, true, err
}

func withPlan(task string, points []string) string {
	if len(points) == 0 {
		return task
	}
	return task + "\n\nThe user agreed to this plan, follow it:\n- " + strings.Join(points, "\n- ")
}

// make writes and checks a new exercise without showing it. missing is as in
// write.
func (s *Server) make(ctx context.Context, client ai.Client, lib *h5p.Library, choice ai.Choice, task string, own used) (made *h5p.Package, missing string, err error) {
	prefs := s.preferences()
	language := prefs.language(lib, choice.Language)
	pkg, err := h5p.Create(choice.Title, language, lib, s.types)
	if err == nil {
		err = s.prefer(pkg, lib, prefs)
	}
	if err != nil {
		return nil, "", err
	}
	for _, check := range []bool{false, true} {
		content := pkg.Content()
		brief, err := lib.Brief(content, s.types)
		if err != nil {
			pkg.Close()
			return nil, "", err
		}
		request := ai.Request{Task: task, New: !check, Check: check, Language: choice.Language, Form: lib.Outline(s.types), Content: string(brief), Material: own.text(task, "")}
		files := map[string]wished{}
		next, _, lacking, err := s.write(ctx, client, request, lib, s.types, content, files, own)
		if err != nil && check && ctx.Err() == nil {
			log.Print("folder: not checked: ", err)
			break
		}
		if err == nil {
			err = addWishes(pkg, next, files)
		}
		if err == nil {
			err = pkg.SetContent(next)
		}
		if err == nil {
			err = pkg.AddLibraries(s.types)
		}
		if err != nil {
			pkg.Close()
			return nil, "", err
		}
		if missing != "busy" && lacking != "" {
			missing = lacking
		}
	}
	// Also in what the assistant has added.
	if err := switchOff(pkg, prefs.buttons(), lib, s.types); err != nil {
		pkg.Close()
		return nil, "", err
	}
	return pkg, missing, nil
}

// finish saves an exercise under a name that is still free.
func (s *Server) finish(pkg *h5p.Package, into, format string) (string, error) {
	if err := os.MkdirAll(into, 0o755); err != nil {
		return "", err
	}
	ending := folderEndings[format]
	if ending == "" {
		ending = ".h5p"
	}
	s.mu.RLock()
	out := &Server{pkg: pkg, types: s.types, libs: s.types, language: s.language, designs: s.designs, frames: frames{vendor: s.frames.vendor}}
	s.mu.RUnlock()
	large := format == "page" && out.largePage()
	if large {
		ending = ".zip"
	}
	name := freeName(into, strings.TrimSuffix(fileName(pkg), ".h5p"), ending)
	target := filepath.Join(into, name)
	if ending == ".h5p" {
		return name, pkg.Save(target)
	}
	switch {
	case format == "scorm":
		return name, out.saveExport(target, out.writeScorm)
	case format == "scorm2004":
		return name, out.saveExport(target, out.writeScorm2004)
	case large:
		return name, out.saveExport(target, out.writeLargePage)
	}
	return name, out.saveExport(target, func(w io.Writer) error { return out.writePage(w, nil, nil) })
}

// folderState tells the page about the folder, never the other way round.
func (s *Server) folderState(w http.ResponseWriter, r *http.Request) {
	type entry struct {
		Name    string `json:"name"`
		File    string `json:"file"`
		Problem string `json:"problem"`
		Missing string `json:"missing"` // a key of texts.page.pictures
	}
	f := s.folder()
	s.mu.RLock()
	provider := s.settings.AI
	s.mu.RUnlock()
	_, kinds := s.kinds(used{})
	names := []string{}
	for _, kind := range kinds {
		names = append(names, kind.Name)
	}
	files, _, err := f.waiting()
	list := []entry{}
	for name, done := range f.Done {
		list = append(list, entry{name, done.File, done.Problem, done.Missing})
	}
	slices.SortFunc(list, func(a, b entry) int { return strings.Compare(a.Name, b.Name) })
	limit := f.Limit
	if limit == 0 {
		limit = folderLimit
	}
	m := &s.machine
	m.mu.Lock()
	now, why := m.now, m.why
	m.mu.Unlock()
	reply(w, map[string]any{"path": short(f.Path), "output": folderOutput, "missing": f.Path != "" && err != nil, "on": f.On, "kind": f.Kind, "kinds": names, "task": f.Task,
		"format": f.Format, "limit": limit, "count": f.Count, "waiting": len(files), "done": list, "now": now, "problem": why,
		"only": len(f.Only), "cost": documentCost(provider)})
}

// documentCost estimates the exercise from one document of the folder.
func documentCost(provider string) float64 { return ai.Cost(provider, 2*(maxMaterial+20000), 3) }

// changeFolder keeps what the user chose. Only the dialog of the system names
// a folder.
func (s *Server) changeFolder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Pick, On           bool
		Again              string // name of a document to try once more
		Start              bool   // the user turns it on, not only a setting
		Kind, Task, Format string
		Limit              int
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	picked := ""
	if body.Pick {
		if s.AskMaterial == nil {
			fail(w, http.StatusNotImplemented, errors.New("folders can only be picked in the window"))
			return
		}
		paths, err := s.AskMaterial(true)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		if len(paths) > 0 {
			picked = paths[0]
		}
	}
	on := false
	s.mu.Lock()
	err := s.changeStored(func(f *folder) {
		if picked != "" && picked != f.Path {
			f.Path, f.Done, f.Only, body.On = picked, nil, nil, false // look at it first
		}
		if folderEndings[body.Format] != "" {
			f.Format = body.Format
		}
		f.On, f.Kind, f.Task, f.Limit = body.On && f.Path != "", body.Kind, strings.TrimSpace(body.Task), min(max(body.Limit, 1), 1000)
		delete(f.Done, body.Again)
		if f.Only != nil && body.Again != "" && !slices.Contains(f.Only, body.Again) {
			f.Only = append(slices.Clone(f.Only), body.Again)
		}
		// Turned on after the job is done, it watches the whole folder again.
		if f.Only != nil && body.Start {
			if files, _, err := f.waiting(); err == nil && len(files) == 0 {
				f.Only = nil
			}
		}
		on = f.On
	})
	s.mu.Unlock()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if on {
		s.kickFolder()
	} else {
		s.machine.mu.Lock()
		if s.machine.stop != nil {
			s.machine.stop()
		}
		s.machine.mu.Unlock()
	}
	s.folderState(w, r)
}
