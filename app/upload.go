package app

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"path"
	"slices"
	"strings"
)

const maxUpload = 1 << 30

// File endings that the H5P editor allows per field type.
var uploadTypes = map[string][]string{
	"image": {".png", ".jpg", ".jpeg", ".gif"},
	"audio": {".mp3", ".m4a", ".ogg", ".wav"},
	"video": {".mp4", ".webm", ".ogg"},
	"file":  {".pdf", ".txt", ".csv", ".vtt", ".webvtt", ".gltf", ".glb", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".odt", ".ods", ".odp", ".rtf", ".md"},
}

func init() {
	// Not every system knows these.
	for ending, kind := range map[string]string{
		".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".ogg": "audio/ogg", ".wav": "audio/wav", ".mp4": "video/mp4",
		".webm": "video/webm", ".vtt": "text/vtt", ".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf",
	} {
		mime.AddExtensionType(ending, kind)
	}
}

// upload takes a file from the H5P editor.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	src, header, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	defer r.MultipartForm.RemoveAll()
	defer src.Close()
	var field struct{ Type string }
	json.Unmarshal([]byte(r.FormValue("field")), &field)
	ending := strings.ToLower(path.Ext(header.Filename))
	if !slices.Contains(uploadTypes[field.Type], ending) {
		fail(w, http.StatusUnsupportedMediaType, errors.New("this kind of file does not fit here: "+ending))
		return
	}
	data, err := io.ReadAll(src)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.addMedia(field.Type, ending, data)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	reply(w, result)
}

// addMedia adds a file to the exercise and describes it like H5P does.
func (s *Server) addMedia(kind, ending string, data []byte) (map[string]any, error) {
	result, err := describeMedia(kind, ending, data)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pkg == nil {
		return nil, errNoPackage
	}
	return result, s.pkg.AddMedia(result["path"].(string), data)
}

// describeMedia gives a file its name and returns what H5P stores about it.
func describeMedia(kind, ending string, data []byte) (map[string]any, error) {
	if err := checkMedia(kind, ending, data); err != nil {
		return nil, err
	}
	name := kind + "s/" + kind + "-" + strings.ToLower(rand.Text()[:12]) + ending
	result := map[string]any{"path": name, "mime": mime.TypeByExtension(ending)}
	if kind == "video" && ending == ".ogg" {
		result["mime"] = "video/ogg"
	}
	if kind == "image" {
		size, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, errors.New("this is not a valid picture")
		}
		result["width"], result["height"] = size.Width, size.Height
	}
	return result, nil
}
