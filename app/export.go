package app

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
	"github.com/digitalworkhorse-ai/opencourseauthor/lang"
)

// pageBase is where the files seem to be in a saved web page, see page.js.
const pageBase = "https://opencourseauthor.invalid/"

// maxPage limits the files in a web page. Browsers cannot open much longer
// texts.
const maxPage = 200 << 20

var errPageTooLarge = errors.New("too large for a web page")

var pageHead = template.Must(template.New("").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<meta name="generator" content="OpenCourseAuthor">
<title>{{.Title}}</title>
{{.Notice}}
<style>body{max-width:960px;margin:0 auto;padding:28px 20px;font-family:system-ui,sans-serif}</style>
</head>
<body>
{{.Body}}`))

// exportPage saves the exercise as one web page, which works without a
// learning platform and without internet.
func (s *Server) exportPage(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	large := s.largePage()
	s.mu.RUnlock()
	if large {
		s.export(w, ".zip", s.writeLargePage)
		return
	}
	s.export(w, ".html", func(out io.Writer) error { return s.writePage(out, nil, nil) })
}

// exportScorm saves it for learning platforms that do not know H5P.
func (s *Server) exportScorm(w http.ResponseWriter, r *http.Request) {
	s.export(w, ".zip", s.writeScorm)
}

func (s *Server) exportScorm2004(w http.ResponseWriter, r *http.Request) {
	s.export(w, ".zip", s.writeScorm2004)
}

func (s *Server) export(w http.ResponseWriter, ending string, write func(io.Writer) error) {
	if s.AskPage == nil {
		fail(w, http.StatusNotImplemented, errors.New("web pages can only be saved in the window"))
		return
	}
	s.mu.RLock()
	name := ""
	if s.pkg != nil {
		name = fileName(s.pkg)
		if old := filepath.Ext(name); strings.EqualFold(old, ".h5p") { // "X.H5P" too
			name = strings.TrimSuffix(name, old)
		}
		name += ending
	}
	s.mu.RUnlock()
	if name == "" {
		fail(w, http.StatusConflict, errNoPackage)
		return
	}
	target, err := s.AskPage(name)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	if target == "" {
		reply(w, map[string]any{"saved": false})
		return
	}
	if got := strings.ToLower(filepath.Ext(target)); got != ending && got+"l" != ending {
		target = withEnding(target, ending)
	}
	if err := s.saveExport(target, write); err != nil {
		if errors.Is(err, errPageTooLarge) || errors.Is(err, h5p.ErrTooLarge) {
			err = errors.New(s.Texts().Dialogs["pageTooLarge"])
		}
		fail(w, http.StatusUnprocessableEntity, s.Said(err))
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	reply(w, map[string]any{"saved": true, "file": filepath.Base(target), "packed": ending == ".zip",
		// YouTube does not play in a page that was opened from the disk.
		"youtube": s.pkg != nil && bytes.Contains(s.pkg.Content(), []byte("video/YouTube"))})
}

// saveExport replaces target only when the new file is complete.
func (s *Server) saveExport(target string, write func(io.Writer) error) error {
	file, err := os.CreateTemp(filepath.Dir(target), ".opencourseauthor-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	out := bufio.NewWriter(file)
	s.mu.RLock()
	err = write(out)
	s.mu.RUnlock()
	if err == nil {
		err = out.Flush()
	}
	if err == nil {
		err = file.Chmod(0o644)
	}
	if err == nil {
		err = h5p.Sync(file)
	}
	if err == nil {
		err = file.Close()
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), target)
}

// writePage needs the lock. The last script is optional. beside has the
// addresses of files of the content that are not part of the page.
func (s *Server) writePage(w io.Writer, last []byte, beside map[string]string) error {
	if s.pkg == nil {
		return errNoPackage
	}
	main := s.mainLibrary()
	deps, err := s.pkg.Shown(s.libs)
	if err != nil || main == nil {
		return errNoMainType
	}
	libs := s.libs.Order(deps)
	language := s.pkg.Language(main, s.libs)
	texts := lang.Get(lang.Pick(language)).H5P
	if err := pageHead.Execute(w, map[string]any{"Lang": language, "Title": s.pkg.Manifest.Title, "Body": s.designs.used().body(s.pkg.Manifest.Title),
		"Notice": template.HTML("<!-- Contains H5P (GPL-3.0, https://h5p.org) and H5P content types with open licences. -->")}); err != nil {
		return err
	}

	// Files first, because the scripts look for them.
	size := 0
	add := func(name string, data []byte) error {
		if size += len(data); size > maxPage {
			return errPageTooLarge
		}
		kind := mime.TypeByExtension(path.Ext(name))
		if kind == "" {
			kind = "application/octet-stream"
		}
		fmt.Fprintf(w, "<script type=\"text/x-file\" data-file=\"%s\" data-type=\"%s\">", template.HTMLEscapeString(name), template.HTMLEscapeString(kind))
		encoder := base64.NewEncoder(base64.StdEncoding, w)
		encoder.Write(data)
		encoder.Close()
		_, err := io.WriteString(w, "</script>\n")
		return err
	}
	for name, open := range s.pkg.UsedFiles() {
		if beside["content/"+name] != "" {
			continue
		}
		file, err := open()
		var data []byte
		if err == nil {
			data, err = io.ReadAll(io.LimitReader(file, maxPage+1))
			file.Close()
		}
		if err == nil {
			err = add("content/"+name, data)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	var styles, scripts bytes.Buffer
	vendor := func(name string) ([]byte, error) { return fs.ReadFile(s.frames.vendor, name) }
	used := map[string]bool{} // files of the H5P core that its styles use
	for _, name := range strings.Fields(coreStyles) {
		raw, err := vendor("core/styles/" + name)
		if err != nil {
			return err
		}
		writeStyle(&styles, raw, "core/styles", used)
	}
	for _, name := range strings.Fields(coreScripts) {
		raw, err := vendor("core/js/" + name)
		if err != nil {
			return err
		}
		writeScript(&scripts, raw)
	}
	folders := map[string]string{}
	for _, lib := range libs {
		folders[strings.Replace(lib.String(), " ", "-", 1)] = lib.Folder
		if lib.MachineName == "TimelineJS" {
			// It looks for the address of its script to load the rest.
			writeScript(&scripts, []byte("window.embed_path = '"+pageBase+"libraries/"+lib.Folder+"/';"))
		}
		js, css := lib.Assets()
		for _, f := range css {
			raw, err := readLibrary(lib, f)
			if err != nil {
				return err
			}
			writeStyle(&styles, raw, "libraries/"+path.Dir(f), map[string]bool{})
		}
		for _, f := range js {
			raw, err := readLibrary(lib, f)
			if err != nil {
				return err
			}
			writeScript(&scripts, raw)
		}
		files := lib.Media()
		if lib.MachineName == mathLibrary {
			for _, name := range []string{"base", "nemeth", "en", mathLanguage(language)} {
				if f := lib.File("dist/sre/mathmaps/" + name + ".json"); f != nil && !slices.Contains(files, f) {
					files = append(files, f)
				}
			}
		}
		for _, f := range files {
			raw, err := h5p.ReadFile(f)
			if err == nil {
				if path.Ext(f.Name) == ".css" {
					raw = absolute(raw, "libraries/"+path.Dir(f.Name), map[string]bool{})
				}
				err = add("libraries/"+f.Name, raw)
			}
			if err != nil {
				return err
			}
		}
	}
	if hasAudioRecorder(libs) {
		adapter, err := frameFiles.ReadFile("frame/audio-recorder.js")
		if err != nil {
			return err
		}
		writeScript(&scripts, adapter)
	}
	for name := range used {
		if raw, err := vendor(name); err == nil {
			if err := add(name, raw); err != nil {
				return err
			}
		}
	}

	// Most free licenses ask to name the author. H5P then has a button for it.
	credits := bytes.Contains(s.pkg.Content(), []byte(`"license":"CC BY`))
	integration, err := json.Marshal(map[string]any{
		"url": pageBase + "h5p", "urlLibraries": pageBase + "libraries", "libraryDirectories": folders, "libraryConfig": renderingConfig(language, libs),
		"postUserStatistics": false, "saveFreq": false, "loadedJs": []string{}, "loadedCss": []string{},
		"l10n": map[string]any{"H5P": labels(semantics.L10n, texts)},
		"core": map[string]any{"scripts": []string{}, "styles": []string{}},
		"contents": map[string]any{"cid-1": map[string]any{
			"library": main.String(), "jsonContent": string(s.pkg.Content()), "contentUrl": pageBase + "content",
			"url": "urn:opencourseauthor:page", "metadata": map[string]string{"title": s.pkg.Manifest.Title},
			"displayOptions":  map[string]bool{"frame": credits, "export": false, "embed": false, "copyright": credits, "icon": false},
			"contentUserData": []any{map[string]any{"state": false}}, "scripts": []string{}, "styles": []string{},
		}},
	})
	if err != nil {
		return err
	}
	start, err := frameFiles.ReadFile("frame/page.js")
	if err != nil {
		return err
	}
	w.Write(styles.Bytes())
	fmt.Fprintf(w, "<script type=\"text/x-style\">%s</script>\n", s.designs.used().css())
	var first bytes.Buffer
	if len(beside) > 0 {
		names, err := json.Marshal(beside)
		if err != nil {
			return err
		}
		writeScript(&first, slices.Concat([]byte("window.filesBeside = "), names, []byte(";")))
	}
	writeScript(&first, start)
	writeScript(&first, slices.Concat([]byte("window.H5PIntegration = "), integration, []byte(";")))
	w.Write(first.Bytes())
	if last != nil {
		writeScript(&scripts, last)
	}
	w.Write(scripts.Bytes())
	_, err = io.WriteString(w, "</body>\n</html>\n")
	return err
}

func readLibrary(lib *h5p.Library, full string) ([]byte, error) {
	f := lib.File(strings.TrimPrefix(full, lib.Folder+"/"))
	if f == nil {
		return nil, nil // the browser would also go on without it
	}
	return h5p.ReadFile(f)
}

var scriptEnd = regexp.MustCompile(`(?i)</script|<!--`)

// writeScript keeps the browser from ending the script too early. A lone
// "<script" does no harm, and may be part of "i<scripts.length".
func writeScript(w *bytes.Buffer, raw []byte) {
	w.WriteString("<script>")
	w.Write(scriptEnd.ReplaceAllFunc(raw, func(m []byte) []byte {
		return slices.Concat([]byte(`\x3c`), m[1:])
	}))
	w.WriteString("</script>\n")
}

var styleURL = regexp.MustCompile(`url\(\s*(?:"([^"]*)"|'([^']*)'|([^)'"\s]*))\s*\)`)

// writeStyle keeps the style sheet as text until page.js knows its files.
func writeStyle(w *bytes.Buffer, raw []byte, folder string, used map[string]bool) {
	w.WriteString("<script type=\"text/x-style\">")
	w.Write(bytes.ReplaceAll(absolute(raw, folder, used), []byte("</"), []byte(`<\/`)))
	w.WriteString("</script>\n")
}

// absolute turns the relative addresses in a style sheet from folder into
// addresses that page.js knows.
func absolute(raw []byte, folder string, used map[string]bool) []byte {
	return styleURL.ReplaceAllFunc(raw, func(m []byte) []byte {
		parts := styleURL.FindSubmatch(m)
		address := string(parts[1]) + string(parts[2]) + string(parts[3])
		if address == "" || strings.Contains(address, ":") || address[0] == '#' || strings.HasPrefix(address, "//") {
			return m
		}
		address, _, _ = strings.Cut(address, "?")
		address, _, _ = strings.Cut(address, "#")
		name := path.Join(folder, address)
		used[name] = true
		return []byte("url(" + pageBase + (&url.URL{Path: name}).EscapedPath() + ")")
	})
}
