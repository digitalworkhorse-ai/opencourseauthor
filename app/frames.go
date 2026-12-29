package app

import (
	"crypto/rand"
	"embed"
	"io/fs"
	"net"
	"net/http"
)

//go:embed frame
var frameFiles embed.FS

// frames serves the preview and the H5P editor. Both run scripts from the
// opened file, so they get an address of their own: the browser then keeps
// them away from our page and from /api.
type frames struct {
	mux    *http.ServeMux
	path   string // random, so that other programs and users cannot guess it
	base   string // address with path, empty until ServeFrames
	vendor fs.FS

	coreStyles, coreScripts, editorStyles, editorScripts []string
}

func (f *frames) init(s *Server, vendor fs.FS) {
	f.path, f.vendor = "/"+rand.Text(), vendor
	f.coreStyles = prefix(f.path+"/h5p/core/styles/", coreStyles)
	f.coreScripts = prefix(f.path+"/h5p/core/js/", coreScripts)
	f.editorStyles = append(prefix(f.path+"/h5p/editor/", editorStyles), f.path+"/frame/h5p-editor.css")
	f.editorScripts = append(prefix(f.path+"/h5p/editor/scripts/h5peditor", editorScripts), f.path+"/h5p/editor/ckeditor/ckeditor.js")

	f.mux = http.NewServeMux()
	f.mux.Handle("GET /h5p/core/", http.StripPrefix("/h5p/", http.FileServerFS(vendor)))
	f.mux.Handle("GET /h5p/editor/", http.StripPrefix("/h5p/", http.FileServerFS(vendor)))
	f.mux.HandleFunc("GET /h5p/libraries/{folder}/{name...}", s.libraryFile)
	f.mux.HandleFunc("GET /h5p/content/1/{name...}", s.contentFile)
	f.mux.Handle("GET /frame/", http.FileServerFS(frameFiles))
	f.mux.HandleFunc("GET /play", s.play)
	f.mux.HandleFunc("GET /edit", s.edit)
	f.mux.HandleFunc("GET /ajax/{action}", s.ajax)
	f.mux.HandleFunc("POST /ajax/{action}", s.ajax)
}

// ServeFrames starts the local address for the preview and the H5P editor.
func (s *Server) ServeFrames() error {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	address := listener.Addr().String()
	s.frames.base = "http://" + address + s.frames.path
	handler := http.StripPrefix(s.frames.path, s.frames.mux)
	go http.Serve(listener, LocalOnly(address, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin") // the path is a secret
		handler.ServeHTTP(w, r)
	})))
	return nil
}

// FramesAt is for the editor in a browser, see web. The handler answers requests
// for the preview, which another part of the page passes on from origin.
func (s *Server) FramesAt(origin string) (path string, handler http.Handler) {
	s.frames.base = origin + s.frames.path
	return s.frames.path, http.StripPrefix(s.frames.path, s.frames.mux)
}
