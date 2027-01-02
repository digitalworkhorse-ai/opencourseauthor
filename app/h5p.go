package app

import (
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
	"github.com/digitalworkhorse-ai/opencourseauthor/lang"
)

// Taken from the PHP files of the H5P core, see scripts/h5p-semantics.php.
//
//go:embed h5p_semantics.json
var semanticsRaw []byte

var semantics struct {
	Metadata  json.RawMessage `json:"metadataSemantics"`
	Copyright json.RawMessage `json:"copyrightSemantics"`
	L10n      json.RawMessage `json:"l10n"`
}

func init() {
	if err := json.Unmarshal(semanticsRaw, &semantics); err != nil {
		panic(err)
	}
}

func prefix(base, names string) []string {
	var out []string
	for _, name := range strings.Fields(names) {
		out = append(out, base+name)
	}
	return out
}

// Same order as in h5p.classes.php and h5peditor.class.php.
const (
	coreStyles = `h5p-fonts.css h5p.css h5p-confirmation-dialog.css
		h5p-core-button.css h5p-theme.css h5p-theme-variables.css h5p-tooltip.css h5p-table.css`
	coreScripts = `jquery.js h5p.js h5p-event-dispatcher.js h5p-x-api-event.js
		h5p-x-api.js h5p-content-type.js h5p-confirmation-dialog.js h5p-action-bar.js request-queue.js h5p-tooltip.js`
	editorStyles = `libs/cropper.css styles/css/h5p-hub-client.css
		styles/css/fonts.css styles/css/application.css styles/css/libs/zebra_datepicker.min.css`
	editorScripts = `.js -semantic-structure.js
		-library-selector.js -fullscreen-bar.js -form.js -text.js -html.js -number.js -textarea.js
		-file-uploader.js -file.js -image.js -image-popup.js -av.js -group.js -boolean.js -list.js
		-list-editor.js -library.js -library-list-cache.js -select.js -selector-hub.js -selector-legacy.js
		-dimensions.js -coordinates.js -none.js -metadata.js -metadata-author-widget.js
		-metadata-changelog-widget.js -pre-save.js`
)

var pages = template.Must(template.New("").Parse(`
{{define "head"}}<!doctype html><html lang="{{.Lang}}"><head><meta charset="utf-8"><title>H5P</title>
{{range .Styles}}<link rel="stylesheet" href="{{.}}">{{end}}
<script>window.H5PIntegration = {{.Integration}};</script>
{{range .Scripts}}<script src="{{.}}"></script>{{end}}{{if .Design}}<style>{{.Design}}</style>{{end}}</head>{{end}}
{{define "play"}}{{template "head" .}}<body style="margin:20px;font-family:system-ui,sans-serif">{{.Body}}<script src="{{.Base}}/frame/player.js"></script></body></html>{{end}}
{{define "edit"}}{{template "head" .}}<body style="margin:0"><div id="editor"></div>
<script>window.initial = {{.Initial}};</script><script src="{{.Base}}/frame/h5p-editor.js"></script></body></html>{{end}}
`))

func (s *Server) mainLibrary() *h5p.Library {
	deps, err := s.pkg.Dependencies()
	if err != nil {
		return nil
	}
	for _, d := range deps {
		if d.MachineName == s.pkg.Manifest.MainLibrary {
			return s.libs[d.String()]
		}
	}
	return nil
}

func (s *Server) urls(libs []*h5p.Library) (scripts, styles []string) {
	scripts, styles = []string{}, []string{}
	for _, lib := range libs {
		js, css := lib.Assets()
		for _, f := range js {
			scripts = append(scripts, s.frames.path+"/h5p/libraries/"+f)
		}
		for _, f := range css {
			styles = append(styles, s.frames.path+"/h5p/libraries/"+f)
		}
	}
	return scripts, styles
}

func (s *Server) integration() map[string]any {
	folders := map[string]string{}
	for _, lib := range s.libs {
		folders[strings.Replace(lib.String(), " ", "-", 1)] = lib.Folder
	}
	return map[string]any{
		"url":                s.frames.path + "/h5p",
		"urlLibraries":       s.frames.path + "/h5p/libraries",
		"libraryDirectories": folders,
		"postUserStatistics": false,
		"saveFreq":           false,
		"l10n":               map[string]any{"H5P": labels(semantics.L10n, lang.Get(s.language).H5P)},
		"loadedJs":           []string{},
		"loadedCss":          []string{},
		"contents":           map[string]any{},
	}
}

const mathLibrary = "H5P.MathDisplay"

// mathLanguage is the language in which formulas are read aloud.
func mathLanguage(language string) string {
	language, _, _ = strings.Cut(language, "-")
	if slices.Contains(strings.Fields("af ca da de es fr hi it ko nb nn sv"), language) {
		return language
	}
	return "en"
}

func mathConfig(language string) map[string]any {
	return map[string]any{mathLibrary: map[string]any{"renderer": map[string]any{"mathjax": map[string]any{
		"config": map[string]any{"options": map[string]any{"sre": map[string]any{"locale": mathLanguage(language)}}}}}}}
}

func hasAudioRecorder(libs []*h5p.Library) bool {
	return slices.ContainsFunc(libs, func(lib *h5p.Library) bool { return lib.String() == "H5P.AudioRecorder 1.0" })
}

func renderingConfig(language string, libs []*h5p.Library) map[string]any {
	config := mathConfig(language)
	if hasAudioRecorder(libs) {
		config["H5P.AudioRecorder"] = map[string]any{"preparing": lang.Get(lang.Pick(language)).Page["recorderPreparing"]}
	}
	return config
}

func (s *Server) play(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.pkg == nil {
		http.Error(w, errNoPackage.Error(), http.StatusConflict)
		return
	}
	main, content := s.mainLibrary(), s.pkg.Content()
	deps, err := s.pkg.Shown(s.libs)
	if part := r.FormValue("part"); part != "" && err == nil {
		// One exercise of a video, quiz or page on its own.
		if main, content = s.partAt(part); main != nil {
			deps = append(h5p.Used(content, s.libs), main.Dependency)
		}
	}
	if err != nil || main == nil {
		http.Error(w, said(errNoMainType, lang.Get(s.language)).Error(), http.StatusUnprocessableEntity)
		return
	}
	libs := s.libs.Order(deps)
	scripts, styles := s.urls(libs)
	if hasAudioRecorder(libs) {
		scripts = append(scripts, s.frames.path+"/frame/audio-recorder.js")
	}
	integration := s.integration()
	integration["core"] = map[string]any{"scripts": s.frames.coreScripts, "styles": s.frames.coreStyles}
	integration["loadedJs"], integration["loadedCss"] = scripts, styles
	integration["libraryConfig"] = renderingConfig(s.pkg.Language(s.mainLibrary(), s.libs), libs)
	integration["contents"] = map[string]any{"cid-1": map[string]any{
		"library":         main.String(),
		"jsonContent":     string(content),
		"contentUrl":      s.frames.path + "/h5p/content/1",
		"url":             "urn:opencourseauthor:preview",
		"metadata":        map[string]string{"title": s.pkg.Manifest.Title},
		"displayOptions":  map[string]bool{"frame": false, "export": false, "embed": false, "copyright": false, "icon": false},
		"contentUserData": []any{map[string]any{"state": false}},
		"scripts":         []string{}, "styles": []string{},
	}}
	look := *s.designs.used()
	title := s.pkg.Manifest.Title
	if r.FormValue("part") != "" {
		look.Logo, look.Header, look.Footer = nil, "", ""
	}
	pages.ExecuteTemplate(w, "play", map[string]any{
		"Design": look.css(), "Body": look.body(title),
		"Lang": s.language, "Base": s.frames.path, "Integration": integration,
		"Styles": append(append([]string{}, s.frames.coreStyles...), styles...), "Scripts": append(append([]string{}, s.frames.coreScripts...), scripts...),
	})
}

func (s *Server) edit(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pkg == nil {
		http.Error(w, errNoPackage.Error(), http.StatusConflict)
		return
	}
	main := s.mainLibrary()
	if main == nil {
		http.Error(w, said(errNoMainType, lang.Get(s.language)).Error(), http.StatusUnprocessableEntity)
		return
	}
	s.editing = true
	name := "editor/language/" + s.language + ".js"
	if _, err := fs.Stat(s.frames.vendor, name); err != nil {
		name = "editor/language/en.js" // the H5P editor has fewer languages than we
	}
	translation := s.frames.path + "/h5p/" + name
	integration := s.integration()
	integration["hubIsEnabled"] = false
	integration["editor"] = map[string]any{
		"filesPath": s.frames.path + "/h5p/content/1", "fileIcon": map[string]any{"path": s.frames.path + "/h5p/editor/images/binary-file.png", "width": 50, "height": 50},
		"ajaxPath": s.frames.path + "/ajax/", "libraryUrl": s.frames.path + "/h5p/editor/", "language": s.language, "nodeVersionId": 1,
		"copyrightSemantics": labels(semantics.Copyright, lang.Get(s.language).H5P), "metadataSemantics": labels(semantics.Metadata, lang.Get(s.language).H5P),
		"apiVersion": map[string]int{"majorVersion": 1, "minorVersion": 29},
		"assets": map[string]any{
			"css": append(append([]string{}, s.frames.coreStyles...), s.frames.editorStyles...),
			"js":  append(append(append([]string{}, s.frames.coreScripts...), s.frames.editorScripts...), s.frames.path+"/frame/copyright.js", translation),
		},
	}
	metadata := s.pkg.Metadata()
	if strings.TrimSpace(s.pkg.Manifest.Title) == "" {
		// The H5P editor hands nothing over without a title.
		metadata["title"], _ = json.Marshal(strings.TrimSuffix(fileName(s.pkg), path.Ext(fileName(s.pkg))))
	}
	params, err := json.Marshal(map[string]any{"params": json.RawMessage(s.pkg.Content()), "metadata": metadata})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	pages.ExecuteTemplate(w, "edit", map[string]any{
		"Lang": s.language, "Base": s.frames.path, "Integration": integration, "Styles": s.frames.coreStyles,
		"Scripts": append(append([]string{}, s.frames.coreScripts...), s.frames.path+"/h5p/editor/scripts/h5peditor-editor.js", s.frames.path+"/h5p/editor/scripts/h5peditor-init.js", translation),
		"Initial": map[string]string{"library": main.String(), "params": string(params)},
	})
}

// ajax answers the requests of the H5P editor.
func (s *Server) ajax(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("action") == "files" && r.Method == http.MethodPost {
		s.upload(w, r)
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.pkg == nil {
		fail(w, http.StatusConflict, errNoPackage)
		return
	}
	q := r.URL.Query()
	switch {
	case r.PathValue("action") == "libraries" && q.Get("machineName") != "":
		name := q.Get("machineName") + " " + q.Get("majorVersion") + "." + q.Get("minorVersion")
		lib := s.libs[name]
		if lib == nil {
			fail(w, http.StatusNotFound, errors.New(name+" is not part of this file"))
			return
		}
		reply(w, s.libraryData(lib, q.Get("language"), q.Get("default-language")))
	case r.PathValue("action") == "libraries":
		wanted := map[string]bool{}
		if r.Method == http.MethodPost {
			r.ParseMultipartForm(1 << 20)
			for _, name := range r.Form["libraries[]"] {
				wanted[name] = true
			}
		}
		main := s.mainLibrary()
		list := []any{}
		for _, name := range s.libs.Names() {
			lib := s.libs[name]
			if len(wanted) > 0 && !wanted[name] || len(wanted) == 0 && lib != main {
				continue
			}
			list = append(list, map[string]any{
				"uberName": name, "name": lib.MachineName, "title": lib.Title, "runnable": 1, "restricted": false,
				"majorVersion": lib.MajorVersion, "minorVersion": lib.MinorVersion,
				"metadataSettings": lib.MetadataSettings,
			})
		}
		reply(w, list)
	case r.PathValue("action") == "translations":
		r.ParseMultipartForm(1 << 20)
		found := map[string]string{}
		for _, name := range r.Form["libraries[]"] {
			if lib := s.libs[name]; lib != nil {
				if text, ok := lib.ReadText("language/" + path.Base(q.Get("language")) + ".json"); ok {
					found[name] = text
				}
			}
		}
		reply(w, map[string]any{"success": true, "data": found})
	default:
		fail(w, http.StatusNotImplemented, errors.New("this is not supported yet: "+r.PathValue("action")))
	}
}

func (s *Server) libraryData(lib *h5p.Library, language, defaultLanguage string) map[string]any {
	translation := func(lib *h5p.Library, language string) any {
		if language == "" {
			return nil
		}
		if text, ok := lib.ReadText("language/" + path.Base(language) + ".json"); ok {
			return text
		}
		return nil
	}
	fields, ok := lib.ReadText("semantics.json")
	if !ok {
		fields = "[]"
	}
	needed := s.libs.EditorOrder(lib)
	scripts, styles := s.urls(needed)
	if lib.File("presave.js") != nil {
		scripts = append(scripts, s.frames.path+"/h5p/libraries/"+lib.Folder+"/presave.js")
	}
	translations := map[string]json.RawMessage{}
	for _, dep := range needed {
		text := translation(dep, language)
		if text == nil {
			text = translation(dep, "en")
		}
		if text != nil {
			translations[dep.MachineName] = json.RawMessage(text.(string))
		}
	}
	return map[string]any{
		"name": lib.MachineName, "title": lib.Title,
		"version":   map[string]any{"major": lib.MajorVersion, "minor": lib.MinorVersion},
		"semantics": json.RawMessage(fields), "upgradesScript": nil,
		"language": translation(lib, language), "defaultLanguage": translation(lib, defaultLanguage),
		"languages": lib.Languages(), "javascript": scripts, "css": styles, "translations": translations,
	}
}
