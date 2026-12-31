package app

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

// DesignEnding is the ending of a file with one design. Colleagues pass such
// files on, so everything in it is checked again when it is read.
const DesignEnding = ".ocdesign"

const (
	designFormat  = "OpenCourseAuthor design"
	designVersion = 1
	maxDesign     = 3*maxAsset*4/3 + 1<<16 // three files as base64 and the rest
	maxDesignText = 200                    // letters, as in the fields of the page
)

type sharedDesign struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	Design  design `json:"design"`
}

var errNewerDesign = errors.New("the design is from a newer version")

func readDesign(file string) (design, error) {
	info, err := os.Stat(file)
	if err != nil {
		return design{}, err
	}
	if info.Size() > maxDesign {
		return design{}, errors.New("the file is too large")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return design{}, err
	}
	var in sharedDesign
	if err := json.Unmarshal(raw, &in); err != nil {
		return design{}, err
	}
	d := in.Design
	switch {
	case in.Format != designFormat || in.Version < 1:
		return d, errors.New("this is not a design")
	case in.Version > designVersion:
		return d, errNewerDesign
	case utf8.RuneCountInString(d.Name) > maxDesignText || utf8.RuneCountInString(d.Footer) > maxDesignText:
		return d, errors.New("a text is too long")
	}
	for _, asset := range []*designFile{d.Logo, d.FontFile, d.HeadingFile} {
		if asset != nil && (len(asset.Data) == 0 || len(asset.Data) > maxAsset) {
			return d, errors.New("a file in the design is empty or too large")
		}
	}
	return d, d.check()
}

// freeName adds a number when there is already a design with this name.
func (all *designs) freeName(name string) string {
	free := name
	for i := 2; slices.ContainsFunc(all.List, func(d design) bool { return d.Name == free }); i++ {
		free = name + " " + strconv.Itoa(i)
	}
	return free
}

// importDesign adds a design from a file and uses it. It never replaces one.
func (s *Server) importDesign(w http.ResponseWriter, r *http.Request) {
	if s.AskDesign == nil {
		fail(w, http.StatusNotImplemented, errors.New("designs can only be read in the window"))
		return
	}
	file, err := s.AskDesign("")
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	var d design
	if file != "" {
		if d, err = readDesign(file); err != nil {
			text := "badDesign"
			if errors.Is(err, errNewerDesign) {
				text = "newerDesign"
			}
			fail(w, http.StatusUnprocessableEntity, errors.New(s.Texts().Dialogs[text]))
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if file != "" {
		if d.Name == "" {
			d.Name = strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
		}
		d.ID = rand.Text()[:12]
		if err := s.saveDesigns(func(all *designs) {
			d.Name = all.freeName(d.Name)
			all.List, all.Current = append(all.List, d), d.ID
		}); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.writeDesigns(w)
}

// exportDesign saves the design in use as a file for others.
func (s *Server) exportDesign(w http.ResponseWriter, r *http.Request) {
	if s.AskDesign == nil {
		fail(w, http.StatusNotImplemented, errors.New("designs can only be saved in the window"))
		return
	}
	s.mu.RLock()
	d := *s.designs.used()
	s.mu.RUnlock()
	if d.ID == "" {
		fail(w, http.StatusConflict, errors.New("no design is in use"))
		return
	}
	d.ID = ""
	name := strings.Trim(strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, d.Name), " .")
	if name == "" {
		name = "Design"
	}
	target, err := s.AskDesign(name + DesignEnding)
	if err == nil && target != "" {
		if !strings.EqualFold(filepath.Ext(target), DesignEnding) {
			target = withEnding(target, DesignEnding)
		}
		var out bytes.Buffer
		if err = json.NewEncoder(&out).Encode(sharedDesign{designFormat, designVersion, d}); err == nil {
			err = writeWhole(target, out.Bytes(), 0o644)
		}
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	file := ""
	if target != "" {
		file = filepath.Base(target)
	}
	reply(w, map[string]string{"file": file})
}

// writeWhole never leaves half a file.
func writeWhole(target string, raw []byte, mode fs.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(target), ".opencourseauthor-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.Write(raw); err != nil {
		return err
	}
	if err := file.Chmod(mode); err != nil {
		return err
	}
	if err := h5p.Sync(file); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), target)
}
