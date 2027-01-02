// Package app serves the user interface and the opened package.
package app

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log"
	"maps"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
	"github.com/digitalworkhorse-ai/opencourseauthor/lang"
)

//go:embed ui
var uiFiles embed.FS

// maxBody limits the size of a change that the page sends.
const maxBody = 64 << 20

// Server holds the opened package. The zero value is not usable, see New.
type Server struct {
	turned sync.Map // see turns

	// AskFile lets the user pick a file. It returns "" when cancelled. The
	// path never comes from the page, because content types run their own
	// scripts there.
	AskFile func() (string, error)
	// AskTarget lets the user pick where to save a new file. It returns "" when
	// cancelled.
	AskTarget func(name string) (string, error)
	// AskVideo lets the user pick a video. It returns "" when cancelled.
	AskVideo func() (string, error)
	// AskMedia lets the user pick pictures ("image") or recordings ("audio"). It
	// returns nothing when cancelled.
	AskMedia func(kind string, many bool) ([]string, error)
	// AskPage lets the user pick where to save a web page or SCORM package, AskAsset a logo
	// ("logo") or a font file ("font"). Both return "" when cancelled.
	AskPage  func(name string) (string, error)
	AskAsset func(kind string) (string, error)
	// AskDesign lets the user pick where to save a design, or which one to read
	// when name is empty. It returns "" when cancelled.
	AskDesign func(name string) (string, error)
	// AskMaterial lets the user pick folders or files for a collection. It
	// returns nothing when cancelled. Without it there are no collections.
	AskMaterial func(folder bool) ([]string, error)
	// Version of the program, for the settings. Empty where there is none.
	Version string
	// CheckForUpdates looks for a new version and tells the user what it found.
	// It is nil in programs that do not update themselves.
	CheckForUpdates func()
	// ShowProtocols opens the folder of the protocols for the user. Without it
	// there is no way to show them.
	ShowProtocols func() error
	// MayDiscard asks before unsaved changes are lost.
	MayDiscard func() bool
	// LanguageChanged is called when the language of the program is known or
	// has changed, see Texts.
	LanguageChanged func()
	// SettingsFile keeps the settings, see UseSettings. Without it they are lost
	// at the end.
	SettingsFile string
	// Recent is set where files stay in their place, so that they can be opened
	// again later.
	Recent bool

	mu       sync.RWMutex
	pkg      *h5p.Package
	types    h5p.Libraries // come with the program
	libs     h5p.Libraries // types and what is in the package, which wins
	editing  bool          // the H5P editor is open and may hold changes
	typing   bool          // a field of the page holds text that it has not sent yet
	protocol protocol
	history  h5p.History
	fresh    *h5p.Revision // content of a new exercise before the user changed it
	draft    draft
	buttons  h5p.Buttons // those that the open exercise was made without
	mux      *http.ServeMux
	frames   frames

	unpacked unpacked
	settings settings
	designs  designs
	system   []string // languages of the computer
	language string   // of the program

	designsKept error // why design.json must not be written, see loadDesign

	assistant assistant
	machine   machine
	commons   *commons
	materials materials
}

// UseSettings loads the settings and keeps them in file from now on.
func (s *Server) UseSettings(file string) {
	s.SettingsFile = file
	s.loadSettings()
	s.loadDesign()
	if s.settings.Protocol {
		if err := s.openProtocol(true); err != nil {
			log.Print("protocol: ", err)
		}
	}
}

// New creates a server. vendor contains the folders "core" and "editor", types
// is an archive with the libraries of the content types.
func New(vendor fs.FS, types []byte) (*Server, error) {
	archive, err := zip.NewReader(bytes.NewReader(types), int64(len(types)))
	if err != nil {
		return nil, fmt.Errorf("content types: %w", err)
	}
	s := &Server{mux: http.NewServeMux(), language: "en", commons: newCommons()}
	if s.types, err = h5p.ReadLibraries(archive.File); err != nil {
		return nil, fmt.Errorf("content types: %w", err)
	}
	ui, _ := fs.Sub(uiFiles, "ui")
	s.mux.Handle("GET /", http.FileServerFS(ui))
	// Wails answers this itself in the window. In a browser it is empty.
	s.mux.HandleFunc("GET /wails/runtime.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
	})
	s.mux.HandleFunc("GET /api/state", s.state)
	s.mux.HandleFunc("GET /api/texts", s.texts)
	s.mux.HandleFunc("POST /api/language", s.setLanguage)
	s.mux.HandleFunc("GET /api/preferences", s.getPreferences)
	s.mux.HandleFunc("POST /api/preferences", s.setPreferences)
	s.mux.HandleFunc("POST /api/preferences/reset", s.resetPreferences)
	s.mux.HandleFunc("GET /api/settings", s.about)
	s.mux.HandleFunc("POST /api/updates", s.checkForUpdates)
	s.mux.HandleFunc("POST /api/protocols", s.showProtocols)
	s.mux.HandleFunc("POST /api/protocol", s.switchProtocol)
	s.mux.HandleFunc("POST /api/log", s.pageEvent)
	s.mux.HandleFunc("GET /api/types", s.listTypes)
	s.mux.HandleFunc("POST /api/translate", s.translate)
	s.mux.HandleFunc("POST /api/new", s.create)
	s.mux.HandleFunc("POST /api/open", s.open)
	s.mux.HandleFunc("GET /api/recent", s.listRecent)
	s.mux.HandleFunc("POST /api/recent", s.openRecent)
	s.mux.HandleFunc("POST /api/drop", s.dropped)
	s.mux.HandleFunc("POST /api/drop/open", s.droppedPackage)
	s.mux.HandleFunc("POST /api/history", s.moveHistory)
	s.mux.HandleFunc("POST /api/edits", s.edits)
	s.mux.HandleFunc("POST /api/typing", s.setTyping)
	s.mux.HandleFunc("POST /api/content", s.content)
	s.mux.HandleFunc("POST /api/save", s.save)
	s.mux.HandleFunc("POST /api/part", s.newPart)
	s.mux.HandleFunc("POST /api/pictures/search", s.searchPictures)
	s.mux.HandleFunc("POST /api/pictures/use", s.usePicture)
	s.mux.HandleFunc("GET /api/material", s.listMaterial)
	s.mux.HandleFunc("POST /api/material", s.changeMaterial)
	s.mux.HandleFunc("POST /api/material/files", s.materialFiles)
	s.mux.HandleFunc("POST /api/material/take", s.takeMaterial)
	s.mux.HandleFunc("POST /api/material/read", s.prepareMaterial)
	s.mux.HandleFunc("POST /api/video", s.addVideo)
	s.mux.HandleFunc("POST /api/media", s.pickMedia)
	s.mux.HandleFunc("POST /api/fresh", s.markFresh)
	s.mux.HandleFunc("POST /api/toured", s.toured)
	s.mux.HandleFunc("GET /api/design", s.getDesigns)
	s.mux.HandleFunc("POST /api/design", s.changeDesigns)
	s.mux.HandleFunc("POST /api/design/pick", s.pickAsset)
	s.mux.HandleFunc("POST /api/design/import", s.importDesign)
	s.mux.HandleFunc("POST /api/design/export", s.exportDesign)
	s.mux.HandleFunc("POST /api/page", s.exportPage)
	s.mux.HandleFunc("POST /api/scorm", s.exportScorm)
	s.mux.HandleFunc("POST /api/scorm2004", s.exportScorm2004)
	s.frames.init(s, vendor)
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Another website or a content type cannot send this header without a
	// permission from us, which nobody gets. Only our own page can do that.
	if strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get("X-OpenCourseAuthor") == "" {
		fail(w, http.StatusForbidden, errors.New("not allowed"))
		return
	}
	if s.ProtocolOn() && r.Method == "POST" && r.URL.Path != "/api/log" {
		s.recorded(w, r)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// Open replaces the current package.
func (s *Server) Open(file string) error {
	pkg, err := h5p.Open(file)
	if err != nil {
		return err
	}
	if err := s.use(pkg); err != nil {
		return err
	}
	s.remember(file)
	return nil
}

func (s *Server) use(pkg *h5p.Package) error { return s.useKept(pkg, draft{}) }

// useKept is use for a package that was read from the draft kept, if that has an
// id.
func (s *Server) useKept(pkg *h5p.Package, kept draft) error {
	own, err := pkg.Libraries()
	if err != nil {
		pkg.Close()
		return err
	}
	libs := maps.Clone(s.types)
	maps.Copy(libs, own)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pkg != nil {
		s.keepDraft()
		s.pkg.Close()
	}
	s.dropDraft()
	s.history = h5p.History{}
	s.buttons = h5p.Buttons{}
	s.unpacked.clear()
	s.pkg, s.libs, s.editing, s.typing, s.fresh = pkg, libs, false, false, nil
	if kept.id != "" {
		s.draft = kept
	} else if pkg.Path() == "" {
		s.markStart()
	}
	return nil
}

// Close releases the open file and removes temporary files.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unpacked.clear()
	if s.pkg != nil {
		s.keepDraft()
		s.pkg.Close()
	}
	s.dropDraft()
}

// Unsaved reports whether closing now could lose changes.
func (s *Server) Unsaved() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Neither the H5P editor nor a field in use is in a draft.
	held := s.editing || s.typing
	if s.pkg == nil || !held && (s.isFresh() || s.keepDraft()) {
		return false
	}
	// A draft that cannot be written again is lost, changed here or not.
	return held || s.pkg.Dirty() || s.draft.id != ""
}

// setTyping remembers for Unsaved what only the page knows.
func (s *Server) setTyping(w http.ResponseWriter, r *http.Request) {
	var body struct{ On bool }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	s.typing = body.On
	s.mu.Unlock()
	reply(w, struct{}{})
}

// isFresh reports whether the exercise is new and still empty.
func (s *Server) isFresh() bool {
	return s.fresh != nil && s.pkg.Path() == "" && s.fresh.Equal(s.pkg.Revision())
}

var errNoPackage = errors.New("no file is open")

var errNoMainType = errors.New("the main content type is missing in this file")

func fail(w http.ResponseWriter, code int, err error) {
	log.Printf("%d: %v", code, err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"success": false, "message": err.Error()})
}

// Said returns the reason in words that people understand, in their language.
// The log has the details.
func (s *Server) Said(err error) error { return said(err, s.Texts()) }

func said(err error, texts *lang.Texts) error {
	key := ""
	switch {
	case err == nil:
		return nil
	case errors.Is(err, h5p.ErrDamaged):
		key = "fileDamaged"
	case errors.Is(err, fs.ErrNotExist):
		key = "fileMissing"
	case errors.Is(err, errNoMainType):
		key = "noMainType"
	case errors.Is(err, fs.ErrPermission):
		key = "noAccess"
	case errors.Is(err, syscall.ENOSPC), runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(112)):
		key = "diskFull"
	default:
		return err
	}
	log.Print(err)
	return errors.New(texts.Dialogs[key])
}

func reply(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Print(err)
	}
}

// cancelled answers with the state as it is and says that somebody cancelled.
// The page cannot see that from the state: a new empty exercise looks like the
// one before.
func (s *Server) cancelled(w http.ResponseWriter) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	state := s.stateNow()
	state["cancelled"] = true
	reply(w, state)
}

func (s *Server) writeState(w http.ResponseWriter) {
	reply(w, s.stateNow())
}

// stateNow needs s.mu.
func (s *Server) stateNow() map[string]any {
	if s.pkg == nil {
		return map[string]any{"open": false, "frames": s.frames.base}
	}
	main, language, languages, parts, inner, turns := "", "", []string{}, []string{}, []string{}, []string{}
	if lib := s.mainLibrary(); lib != nil {
		main, language, languages = lib.String(), s.pkg.Language(lib, s.libs), lib.Languages()
		for _, name := range s.parts(lib) {
			if s.libs[name] != nil {
				parts = append(parts, name)
			}
		}
		inner, turns = s.inner(lib), s.turns(lib)
		if name, _, ok := s.turnedContent(language); ok {
			turns = append(slices.Clone(turns), strings.TrimPrefix(name.MachineName, "H5P."))
		}
	}
	return map[string]any{
		"open":    true,
		"frames":  s.frames.base,
		"file":    fileName(s.pkg),
		"title":   s.pkg.Manifest.Title,
		"library": main,
		"content": json.RawMessage(s.pkg.Content()),
		"canUndo": s.history.CanUndo(), "canRedo": s.history.CanRedo(),
		"dirty": s.pkg.Dirty() || s.draft.id != "",
		"fresh": s.isFresh(),
		// of the buttons and messages in the exercise
		"language": language, "languages": languages,
		"parts": parts, // what can be put into the exercise
		"inner": inner, // and what can be in those
		"turns": turns, // what it can be turned into
		// authors, license and so on, for when it becomes a part of another one
		"partMetadata": h5p.PartMetadata(s.pkg.Metadata()),
	}
}

func fileName(pkg *h5p.Package) string {
	if pkg.Path() != "" {
		return filepath.Base(pkg.Path())
	}
	if pkg.Name != "" {
		return pkg.Name
	}
	name := strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`/\:*?"<>|`, r) {
			return -1
		}
		return r
	}, html.UnescapeString(pkg.Manifest.Title)) // the H5P editor escapes it
	// Short enough for every system, with room for a number and an ending.
	for len(name) > maxTitleName {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	name = strings.Trim(name, " .")
	if name == "" {
		name = "exercise"
	}
	if deviceName(name) {
		name = "_" + name
	}
	return name + ".h5p"
}

const maxTitleName = 150 // bytes

// deviceName reports whether Windows takes the name for a device, with any
// ending.
func deviceName(name string) bool {
	stem, _, _ := strings.Cut(name, ".")
	switch stem = strings.ToUpper(strings.TrimRight(stem, " ")); stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	number, port := strings.CutPrefix(stem, "COM")
	if !port {
		number, port = strings.CutPrefix(stem, "LPT")
	}
	return port && utf8.RuneCountInString(number) == 1 && strings.Contains("0123456789¹²³", number)
}

// withEnding adds the ending that a dialog left out. The dialog then did not ask
// about a file with the full name, so one that is there stays.
func withEnding(target, ending string) string {
	folder := filepath.Dir(target)
	return filepath.Join(folder, freeName(folder, filepath.Base(target), ending))
}

// freeName adds a number until there is no file with the name in the folder.
func freeName(folder, name, ending string) string {
	for n := 1; ; n++ {
		full := name + ending
		if n > 1 {
			full = fmt.Sprintf("%s (%d)%s", name, n, ending)
		}
		if _, err := os.Lstat(filepath.Join(folder, full)); err != nil {
			return full
		}
	}
}

// listTypes returns the names of the content types that can be created.
func (s *Server) listTypes(w http.ResponseWriter, r *http.Request) {
	all := map[string]bool{}
	names := s.types.Newest().Names()
	for _, name := range names {
		for _, language := range s.types[name].Languages() {
			all[language] = true
		}
	}
	reply(w, map[string]any{"types": names, "languages": slices.Sorted(maps.Keys(all))})
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Library, Title, Language string
		Keep                     bool // files, authors, license and so on go along
		Turn                     bool // and so does the content, see h5p.Turn
		Example                  bool // one of ours, which stays as it is
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	lib := s.types[body.Library]
	if lib == nil || lib.Runnable != 1 {
		fail(w, http.StatusNotFound, errors.New("unknown content type"))
		return
	}
	body.Keep = body.Keep || body.Turn
	// Nothing is lost if the content goes along.
	if !body.Keep && s.MayDiscard != nil && !s.MayDiscard() {
		s.cancelled(w)
		return
	}
	pkg, err := h5p.Create(body.Title, path.Base(body.Language), lib, s.types)
	// What goes along wins over the preferences.
	var prefs preferences
	if err == nil && !body.Keep && !body.Example {
		prefs = s.preferences()
		err = s.prefer(pkg, lib, prefs)
	}
	if err == nil && body.Keep {
		err = s.takeMedia(pkg)
	}
	if err == nil && body.Keep {
		err = s.takeMetadata(pkg)
	}
	if err == nil && body.Turn {
		err = s.takeContent(pkg, lib, path.Base(body.Language))
	}
	if err == nil {
		err = s.use(pkg)
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.mu.Lock()
	if s.pkg == pkg {
		s.buttons = prefs.buttons()
	}
	s.mu.Unlock()
	s.state(w, r)
}

// takeMedia copies the pictures, recordings and videos of the open exercise.
func (s *Server) takeMedia(to *h5p.Package) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.pkg == nil {
		return errNoPackage
	}
	for name, open := range s.pkg.UsedFiles() {
		file, err := open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(file)
		file.Close()
		if err == nil {
			err = to.AddMedia(name, data)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// turnedContent returns the content of the open exercise for the other type
// that it can be turned into without loss, and that type. s.mu must be held.
func (s *Server) turnedContent(language string) (*h5p.Library, json.RawMessage, bool) {
	from := s.mainLibrary()
	if from == nil || h5p.TurnsTo(from.MachineName) == "" {
		return nil, nil, false
	}
	for _, to := range s.types.Newest() {
		if to.MachineName != h5p.TurnsTo(from.MachineName) {
			continue
		}
		content, ok := h5p.Turn(s.pkg.Content(), s.pkg.Metadata(), from, to, language, s.types)
		return to, content, ok
	}
	return nil, nil, false
}

// takeMetadata copies authors, license and so on of the open exercise. The
// title and language are already set.
func (s *Server) takeMetadata(to *h5p.Package) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.pkg == nil {
		return errNoPackage
	}
	metadata := s.pkg.Metadata()
	delete(metadata, "title")
	delete(metadata, "defaultLanguage")
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	return to.SetMetadata(raw)
}

// takeContent fills the new exercise of type lib with the content of the open
// one.
func (s *Server) takeContent(to *h5p.Package, lib *h5p.Library, language string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.pkg == nil {
		return errNoPackage
	}
	target, content, ok := s.turnedContent(language)
	if !ok || target.String() != lib.String() {
		return errors.New("this exercise cannot be turned into " + lib.MachineName)
	}
	if err := to.SetContent(content); err != nil {
		return err
	}
	return to.AddLibraries(s.types)
}

// turns returns the types that can hold the open exercise as it is, by name.
func (s *Server) turns(main *h5p.Library) []string {
	if known, ok := s.turned.Load(main.String()); ok {
		return known.([]string)
	}
	names := []string{}
	for _, lib := range s.types.Newest() {
		if lib.Runnable == 1 && slices.Contains(lib.Parts(), main.String()) {
			names = append(names, strings.TrimPrefix(lib.MachineName, "H5P."))
		}
	}
	slices.Sort(names)
	s.turned.Store(main.String(), names)
	return names
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	s.writeState(w)
}

func (s *Server) open(w http.ResponseWriter, r *http.Request) {
	if s.AskFile == nil {
		fail(w, http.StatusNotImplemented, errors.New("start the program with a file name"))
		return
	}
	file, err := s.AskFile()
	if err == nil && file == "" {
		s.cancelled(w)
		return
	}
	if err == nil {
		err = s.Open(file)
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, s.Said(err))
		return
	}
	s.state(w, r)
}

// change decodes the request, runs f on the package and returns the new state.
func change[T any](s *Server, w http.ResponseWriter, r *http.Request, f func(T) error) {
	var body T
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pkg == nil {
		fail(w, http.StatusConflict, errNoPackage)
		return
	}
	if err := s.history.Record(s.pkg, func() error { return f(body) }); err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.keepSoon()
	s.writeState(w)
}

func (s *Server) moveHistory(w http.ResponseWriter, r *http.Request) {
	var body struct{ Redo bool }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pkg == nil || s.editing {
		fail(w, http.StatusConflict, errors.New("finish editing before moving through history"))
		return
	}
	s.history.Move(s.pkg, body.Redo)
	s.keepSoon()
	s.writeState(w)
}

func (s *Server) edits(w http.ResponseWriter, r *http.Request) {
	change(s, w, r, func(edits []h5p.Edit) error {
		for _, e := range edits {
			for i, step := range e.Path {
				if n, ok := step.(float64); ok {
					e.Path[i] = int(n)
				}
			}
		}
		before := s.pkg.Content()
		if err := s.pkg.Apply(edits...); err != nil {
			return err
		}
		named, err := s.pkg.Dependencies()
		if err != nil {
			return err
		}
		shown, err := s.pkg.Shown(s.libs)
		if err != nil {
			return err
		}
		if len(shown) == len(named) && !slices.ContainsFunc(edits, func(e h5p.Edit) bool { return bytes.Contains(e.Value, []byte(`"library"`)) }) {
			return nil
		}
		err = s.pkg.AddLibraries(s.libs)
		if err != nil {
			s.pkg.SetContent(before)
		}
		return err
	})
}

type editorContent struct {
	Library string `json:"library"`
	Params  struct {
		Params   json.RawMessage `json:"params"`
		Metadata json.RawMessage `json:"metadata"`
	} `json:"params"`
	Done bool `json:"done"` // the H5P editor is being closed
}

func (s *Server) content(w http.ResponseWriter, r *http.Request) {
	change(s, w, r, func(c editorContent) error {
		if main := s.mainLibrary(); main == nil || c.Library != main.String() {
			return errors.New("changing the content type is not supported yet")
		}
		if err := s.pkg.SetContent(c.Params.Params); err != nil {
			return err
		}
		if err := s.pkg.AddLibraries(s.libs); err != nil {
			return err
		}
		if len(c.Params.Metadata) > 0 {
			if err := s.pkg.SetMetadata(c.Params.Metadata); err != nil {
				return err
			}
		}
		s.editing = !c.Done
		return nil
	})
}

func (s *Server) save(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	pkg, target, name := s.pkg, "", ""
	if pkg != nil {
		target, name = pkg.Path(), fileName(pkg)
	}
	s.mu.RUnlock()
	if pkg != nil && target == "" {
		if s.AskTarget == nil {
			fail(w, http.StatusNotImplemented, errors.New("new files can only be saved in the window"))
			return
		}
		var err error
		if target, err = s.AskTarget(name); err != nil {
			fail(w, http.StatusUnprocessableEntity, err)
			return
		}
		if target == "" {
			s.state(w, r)
			return
		}
		if !strings.EqualFold(filepath.Ext(target), ".h5p") {
			target = withEnding(target, ".h5p")
		}
	}
	change(s, w, r, func(struct{}) error {
		if s.pkg != pkg {
			return errors.New("another file was opened")
		}
		err := pkg.Save(target)
		if err == nil {
			s.rememberLocked(target)
			if s.draft.id != "" {
				if err := s.removeDraft(s.draft.id); err != nil {
					log.Print("draft: ", err)
				}
				s.dropDraft()
			}
		}
		// Saving opens the file again, so the libraries in it have to be found again.
		own, findErr := pkg.Libraries()
		maps.Copy(s.libs, own)
		return said(errors.Join(err, findErr), lang.Get(s.language)) // the lock is taken
	})
}

func (s *Server) libraryFile(w http.ResponseWriter, r *http.Request) {
	folder, name := r.PathValue("folder"), r.PathValue("name")
	s.serve(w, r, name, func() (io.ReadSeeker, error) {
		for _, lib := range s.libs {
			if f := lib.File(name); lib.Folder == folder && f != nil {
				return s.unpacked.open(f)
			}
		}
		return nil, fs.ErrNotExist
	})
}

func (s *Server) contentFile(w http.ResponseWriter, r *http.Request) {
	name := path.Join("content", r.PathValue("name"))
	s.serve(w, r, name, func() (io.ReadSeeker, error) {
		if s.pkg == nil {
			return nil, fs.ErrNotExist
		}
		if data, ok := s.pkg.Media(name); ok {
			return bytes.NewReader(data), nil
		}
		f := s.pkg.File(name)
		if f == nil || f.FileInfo().IsDir() {
			return nil, fs.ErrNotExist
		}
		return s.unpacked.open(f)
	})
}

// serve holds the lock only while find runs. Browsers take their time with
// videos, and changes must not wait for that.
func (s *Server) serve(w http.ResponseWriter, r *http.Request, name string, find func() (io.ReadSeeker, error)) {
	s.mu.RLock()
	file, err := find()
	s.mu.RUnlock()
	if errors.Is(err, fs.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	kind := mime.TypeByExtension(path.Ext(name))
	if kind == "" {
		kind = "application/octet-stream"
	}
	w.Header().Set("Content-Type", kind)
	http.ServeContent(w, r, "", time.Time{}, file)
}
