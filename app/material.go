package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
	"github.com/digitalworkhorse-ai/opencourseauthor/material"
)

// collection is material that is there for every exercise: folders and files
// that stay where they are.
type collection struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Use   bool     `json:"use"` // the assistant may read the documents
	Paths []string `json:"paths"`
}

func (c collection) files() []material.File {
	var list []material.File
	for _, path := range c.Paths {
		found, _ := material.Find(path) // it may be on a drive that is not there
		for _, file := range found {
			if !slices.ContainsFunc(list, func(f material.File) bool { return f.Path == file.Path }) {
				list = append(list, file)
			}
		}
	}
	return list
}

// MaterialEndings is for the file dialog, for example "*.pdf;*.png".
func MaterialEndings() string { return "*" + strings.Join(material.Endings(), ";*") }

// materials remembers what was read. The page names a file by an id that only
// files in the collections have.
type materials struct {
	reader material.Reader
	mu     sync.Mutex
	files  map[string]material.File
	small  map[string]string
	shown  map[string][]string // sources of each collection, as the page lists them
}

func (s *Server) collections() []collection {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.settings.Material)
}

// short writes a path as people know it.
func short(path string) string {
	home, _ := os.UserHomeDir()
	if inside, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok && home != "" {
		return "~" + string(filepath.Separator) + inside
	}
	return path
}

func (s *Server) listMaterial(w http.ResponseWriter, r *http.Request) {
	type source struct {
		Name    string `json:"name"`
		Missing bool   `json:"missing"`
	}
	type shown struct {
		ID      string         `json:"id"`
		Name    string         `json:"name"`
		Use     bool           `json:"use"`
		Sources []source       `json:"sources"`
		Count   map[string]int `json:"count"`
	}
	list := []shown{}
	sources := map[string][]string{}
	for _, c := range s.collections() {
		sources[c.ID] = c.Paths
		one := shown{c.ID, c.Name, c.Use, []source{}, map[string]int{material.Document: 0, material.Picture: 0, material.Video: 0}}
		for _, path := range c.Paths {
			_, err := os.Stat(path)
			one.Sources = append(one.Sources, source{short(path), err != nil})
		}
		for _, file := range c.files() {
			one.Count[file.Kind]++
		}
		list = append(list, one)
	}
	s.materials.mu.Lock()
	s.materials.shown = sources
	s.materials.mu.Unlock()
	reply(w, map[string]any{"collections": list, "possible": s.AskMaterial != nil})
}

// changeMaterial changes the collections, never the files in them.
func (s *Server) changeMaterial(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Do     string // new, add, name, use, leave (a source) or remove
		ID     string
		Name   string
		Use    bool
		Folder bool
		Source int
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var paths []string
	if body.Do == "add" {
		if s.AskMaterial == nil {
			fail(w, http.StatusNotImplemented, errors.New("folders can only be picked in the window"))
			return
		}
		var err error
		if paths, err = s.AskMaterial(body.Folder); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		if len(paths) == 0 { // cancelled
			s.listMaterial(w, r)
			return
		}
	}
	// The page names a source by its place in the list that it shows. Another
	// window may have changed the collection since, so find the path there.
	leave := ""
	if body.Do == "leave" {
		s.materials.mu.Lock()
		if seen := s.materials.shown[body.ID]; body.Source >= 0 && body.Source < len(seen) {
			leave = seen[body.Source]
		}
		s.materials.mu.Unlock()
	}
	err := s.editMaterial(func(list []collection) ([]collection, error) {
		i := slices.IndexFunc(list, func(c collection) bool { return c.ID == body.ID })
		if body.Do == "new" || body.Do == "add" && body.ID == "" {
			name := strings.TrimSpace(body.Name)
			if len(paths) > 0 {
				if name = filepath.Base(paths[0]); !body.Folder {
					name = filepath.Base(filepath.Dir(paths[0]))
				}
			}
			list, i = append(list, collection{ID: strings.ToLower(rand.Text()[:10]), Name: name, Use: true}), len(list)
		}
		if i < 0 {
			return nil, errors.New("this collection does not exist")
		}
		c := &list[i]
		c.Paths = slices.Clone(c.Paths)
		switch body.Do {
		case "add":
			for _, path := range paths {
				if !slices.Contains(c.Paths, path) {
					c.Paths = append(c.Paths, path)
				}
			}
		case "name":
			if name := strings.TrimSpace(body.Name); name != "" {
				c.Name = name
			}
		case "use":
			c.Use = body.Use
		case "leave":
			if leave == "" {
				return nil, errors.New("this folder is not in the collection")
			}
			c.Paths = slices.DeleteFunc(c.Paths, func(path string) bool { return path == leave })
		case "remove":
			list = slices.Delete(list, i, i+1)
		}
		return list, nil
	})
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.listMaterial(w, r)
}

func (s *Server) editMaterial(change func([]collection) ([]collection, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveSettings(func(all *settings) (err error) {
		all.Material, err = change(all.Material)
		return err
	})
}

// materialFiles lists pictures or videos from all collections.
func (s *Server) materialFiles(w http.ResponseWriter, r *http.Request) {
	var body struct{ Kind, Words string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	type shown struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Preview string `json:"preview,omitempty"`
	}
	const most = 24
	list := []shown{}
	more := false
	m := &s.materials
	var paths []material.File
	for _, c := range s.collections() {
		for _, file := range c.files() {
			id := sha256.Sum256([]byte(file.Path))
			one := shown{ID: hex.EncodeToString(id[:12]), Name: filepath.Base(file.Path)}
			about := strings.ToLower(c.Name + " " + filepath.Base(filepath.Dir(file.Path)) + " " + one.Name)
			fits := !slices.ContainsFunc(strings.Fields(strings.ToLower(body.Words)), func(word string) bool { return !strings.Contains(about, word) })
			if file.Kind != body.Kind || !fits || slices.ContainsFunc(list, func(other shown) bool { return other.ID == one.ID }) {
				continue
			}
			if len(list) == most {
				more = true
				break
			}
			list, paths = append(list, one), append(paths, file)
			m.mu.Lock()
			if m.files == nil {
				m.files, m.small = map[string]material.File{}, map[string]string{}
			}
			m.files[one.ID] = file
			m.mu.Unlock()
		}
	}
	if body.Kind == material.Picture {
		var wait sync.WaitGroup
		slots := make(chan bool, max(1, runtime.NumCPU()/2))
		for i := range list {
			wait.Go(func() {
				slots <- true
				defer func() { <-slots }()
				list[i].Preview = m.preview(paths[i])
			})
		}
		wait.Wait()
		list = slices.DeleteFunc(list, func(one shown) bool { return one.Preview == "" })
	}
	reply(w, map[string]any{"files": list, "more": more})
}

// takeMaterial puts a picture or video from a collection into the exercise.
func (s *Server) takeMaterial(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	s.materials.mu.Lock()
	file, ok := s.materials.files[body.ID]
	s.materials.mu.Unlock()
	kind := map[string]string{material.Picture: "image", material.Video: "video"}[file.Kind]
	if !ok || kind == "" {
		fail(w, http.StatusNotFound, errors.New("this file is not in your material"))
		return
	}
	ending, data, err := readPicked(kind, func() (string, error) { return file.Path, nil })
	var result map[string]any
	if err == nil {
		result, err = s.addMedia(kind, ending, data)
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	reply(w, result)
}

const (
	smallWidth = 320
	maxPixels  = 80_000_000
)

// preview returns a small version of a picture as data URL, or nothing if it
// is no picture.
func (m *materials) preview(file material.File) string {
	key := fmt.Sprint(file.Path, file.Size, file.Modified.UnixNano())
	m.mu.Lock()
	small, ok := m.small[key]
	m.mu.Unlock()
	if ok {
		return small
	}
	raw, err := os.ReadFile(file.Path)
	if err != nil {
		return ""
	}
	if size, _, err := image.DecodeConfig(bytes.NewReader(raw)); err != nil || size.Width*size.Height > maxPixels {
		return ""
	}
	large, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return ""
	}
	var out bytes.Buffer
	if jpeg.Encode(&out, shrink(large), &jpeg.Options{Quality: 80}) != nil {
		return ""
	}
	small = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(out.Bytes())
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.small) > 400 {
		clear(m.small)
	}
	m.small[key] = small
	return small
}

// shrink takes the average of a few points for each new one, on white.
func shrink(large image.Image) image.Image {
	from := large.Bounds()
	width := min(smallWidth, from.Dx())
	height := max(1, from.Dy()*width/max(1, from.Dx()))
	small := image.NewRGBA(image.Rect(0, 0, width, height))
	const points = 3
	for y := range height {
		for x := range width {
			var r, g, b uint32
			for i := range points * points {
				px := from.Min.X + (x*points+i%points)*from.Dx()/(width*points)
				py := from.Min.Y + (y*points+i/points)*from.Dy()/(height*points)
				pr, pg, pb, pa := large.At(px, py).RGBA()
				r, g, b = r+pr+0xffff-pa, g+pg+0xffff-pa, b+pb+0xffff-pa
			}
			small.SetRGBA(x, y, color.RGBA{uint8(r / points / points >> 8), uint8(g / points / points >> 8), uint8(b / points / points >> 8), 255})
		}
	}
	return small
}

const (
	maxMaterial  = 60000 // letters that go to the assistant
	maxDocuments = 400
	maxNames     = 80
)

// used is the material for one request to the assistant.
type used struct {
	passages []material.Passage
	pictures map[string]string // name to path, also videos
	silent   []string          // documents without text
	count    int               // documents that were read
}

// readMaterial reads the documents in the collections that are switched on.
func (s *Server) readMaterial(ctx context.Context) used {
	u := used{pictures: map[string]string{}}
	for _, c := range s.collections() {
		if !c.Use {
			continue
		}
		for _, file := range c.files() {
			name := filepath.Base(file.Path)
			if file.Kind != material.Document {
				u.pictures[name] = file.Path
			}
			if file.Kind != material.Document || u.count+len(u.silent) >= maxDocuments || ctx.Err() != nil {
				continue
			}
			pages, err := s.materials.reader.Pages(file)
			if err != nil {
				u.silent = append(u.silent, name)
				continue
			}
			u.count++
			for _, page := range pages {
				u.passages = append(u.passages, material.Split(name, page)...)
			}
		}
	}
	return u
}

// prepareMaterial reads everything before a request, so that the page can say
// what takes so long, and tells which documents have no text.
func (s *Server) prepareMaterial(w http.ResponseWriter, r *http.Request) {
	u := s.readMaterial(r.Context())
	if u.silent == nil {
		u.silent = []string{}
	}
	reply(w, map[string]any{"documents": u.count, "silent": u.silent})
}

func (u *used) hasVideo() bool {
	for name := range u.pictures {
		if slices.Contains(uploadTypes["video"], strings.ToLower(filepath.Ext(name))) {
			return true
		}
	}
	return false
}

// text writes the material for the assistant. Passages have numbers, so that
// it can say which ones it used.
func (u *used) text(task, exercise string) string {
	u.passages = material.Choose(u.passages, task, exercise, maxMaterial)
	var out strings.Builder
	for i, p := range u.passages {
		fmt.Fprintf(&out, "[%d] %s", i+1, p.File)
		if p.Page > 0 {
			fmt.Fprintf(&out, ", page %d", p.Page)
		}
		fmt.Fprintf(&out, "\n%s\n\n", p.Text)
	}
	if len(u.pictures) > 0 {
		names := []material.Passage{}
		for name := range u.pictures {
			names = append(names, material.Passage{File: name, Text: name})
		}
		slices.SortFunc(names, func(a, b material.Passage) int { return strings.Compare(a.File, b.File) })
		if len(names) > maxNames {
			names = material.Choose(names, task, exercise, 2000)
		}
		out.WriteString("Pictures and videos of the user, {\"search\": \"file:NAME\"} takes one. If a name fits, take it instead of searching for words:\n")
		for _, name := range names {
			fmt.Fprintf(&out, "file:%s\n", name.File)
		}
	}
	return out.String()
}

// source is a document that the assistant used.
type source struct {
	File   string `json:"file"`
	Pages  string `json:"pages"`
	Slides bool   `json:"slides"`
}

func (u *used) sources(answer ai.Answer) []source {
	pages, order := map[string][]int{}, []string{}
	for _, n := range answer.Sources {
		if n < 1 || n > len(u.passages) {
			continue
		}
		p := u.passages[n-1]
		if _, ok := pages[p.File]; !ok {
			order = append(order, p.File)
			pages[p.File] = nil
		}
		if p.Page > 0 {
			pages[p.File] = append(pages[p.File], p.Page)
		}
	}
	list := []source{}
	for _, name := range order {
		ending := strings.ToLower(filepath.Ext(name))
		list = append(list, source{name, material.Numbers(pages[name]), ending == ".pptx" || ending == ".odp"})
	}
	return list
}
