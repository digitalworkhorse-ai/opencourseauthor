// Package app serves the user interface and the opened package.
package app

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"sync"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

//go:embed ui
var uiFiles embed.FS

// Files up to this size are unpacked in memory, so that players can jump
// around in audio and video.
const maxBuffered = 64 << 20

// Server holds the opened package. The zero value is not usable, see New.
type Server struct {
	// AskFile lets the user pick a file. It returns "" when cancelled. The
	// path never comes from the page, because content types run their own
	// scripts there.
	AskFile func() (string, error)

	mu      sync.RWMutex
	pkg     *h5p.Package
	libs    h5p.Libraries
	editing bool // the H5P editor is open and may hold changes
	mux     *http.ServeMux
}

// New creates a server. vendor contains the folders "core" and "editor".
func New(vendor fs.FS) *Server {
	s := &Server{mux: http.NewServeMux()}
	ui, _ := fs.Sub(uiFiles, "ui")
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.Handle("GET /h5p/core/", http.StripPrefix("/h5p/", http.FileServerFS(vendor)))
	s.mux.Handle("GET /h5p/editor/", http.StripPrefix("/h5p/", http.FileServerFS(vendor)))
	s.mux.HandleFunc("GET /h5p/libraries/{name...}", s.packageFile(""))
	s.mux.HandleFunc("GET /h5p/content/1/{name...}", s.packageFile("content"))
	// Wails answers this itself in the window. In a browser it is empty.
	s.mux.HandleFunc("GET /wails/runtime.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
	})
	s.mux.HandleFunc("GET /play", s.play)
	s.mux.HandleFunc("GET /edit", s.edit)
	s.mux.HandleFunc("GET /ajax/{action}", s.ajax)
	s.mux.HandleFunc("POST /ajax/{action}", s.ajax)
	s.mux.HandleFunc("GET /api/state", s.state)
	s.mux.HandleFunc("POST /api/open", s.open)
	s.mux.HandleFunc("POST /api/edits", s.edits)
	s.mux.HandleFunc("POST /api/content", s.content)
	s.mux.HandleFunc("POST /api/save", s.save)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	s.mux.ServeHTTP(w, r)
}

// Open replaces the current package.
func (s *Server) Open(file string) error {
	pkg, err := h5p.Open(file)
	if err != nil {
		return err
	}
	libs, err := pkg.Libraries()
	if err != nil {
		pkg.Close()
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pkg != nil {
		s.pkg.Close()
	}
	s.pkg, s.libs, s.editing = pkg, libs, false
	return nil
}

// Unsaved reports whether closing now could lose changes.
func (s *Server) Unsaved() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.pkg != nil && (s.editing || s.pkg.Dirty())
}

var errNoPackage = errors.New("no file is open")

func fail(w http.ResponseWriter, code int, err error) {
	log.Printf("%d: %v", code, err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"success": false, "message": err.Error()})
}

func reply(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Print(err)
	}
}

func (s *Server) writeState(w http.ResponseWriter) {
	if s.pkg == nil {
		reply(w, map[string]any{"open": false})
		return
	}
	main := ""
	if lib := s.mainLibrary(); lib != nil {
		main = lib.String()
	}
	reply(w, map[string]any{
		"open":    true,
		"file":    filepath.Base(s.pkg.Path()),
		"title":   s.pkg.Manifest.Title,
		"library": main,
		"content": json.RawMessage(s.pkg.Content()),
		"dirty":   s.pkg.Dirty(),
	})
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
	if err == nil && file != "" {
		err = s.Open(file)
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.state(w, r)
}

// change decodes the request, runs f on the package and returns the new state.
func change[T any](s *Server, w http.ResponseWriter, r *http.Request, f func(T) error) {
	var body T
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBuffered)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pkg == nil {
		fail(w, http.StatusConflict, errNoPackage)
		return
	}
	if err := f(body); err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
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
		return s.pkg.Apply(edits...)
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
	change(s, w, r, func(struct{}) error { return s.pkg.Save(s.pkg.Path()) })
}

func (s *Server) packageFile(folder string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		defer s.mu.RUnlock()
		name := path.Join(folder, r.PathValue("name"))
		var f *zip.File
		if s.pkg != nil {
			f = s.pkg.File(name)
		}
		if f == nil || f.FileInfo().IsDir() {
			http.NotFound(w, r)
			return
		}
		if err := serveZipFile(w, r, f); err != nil {
			fail(w, http.StatusInternalServerError, err)
		}
	}
}

func serveZipFile(w http.ResponseWriter, r *http.Request, f *zip.File) error {
	kind := mime.TypeByExtension(path.Ext(f.Name))
	if kind == "" {
		kind = "application/octet-stream"
	}
	w.Header().Set("Content-Type", kind)
	if f.Method == zip.Store {
		raw, err := f.OpenRaw()
		if err != nil {
			return err
		}
		if seeker, ok := raw.(io.ReadSeeker); ok {
			http.ServeContent(w, r, "", time.Time{}, seeker)
			return nil
		}
	}
	src, err := f.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	if f.UncompressedSize64 > maxBuffered {
		_, err = io.Copy(w, src)
		return err
	}
	data, err := io.ReadAll(io.LimitReader(src, maxBuffered+1))
	if err != nil {
		return err
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	return nil
}
