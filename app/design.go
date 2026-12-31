package app

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// design is the look of a company. Designs belong to the computer and not to
// an exercise, because an .h5p file has no place for them.
type design struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Color       string      `json:"color"`      // "#1a2b3c", empty: as in H5P
	Second      string      `json:"second"`     // of answers and cards, empty: Color
	Background  string      `json:"background"` // behind the exercise, empty: white
	Font        string      `json:"font"`       // one of fonts, "own" or empty
	Heading     string      `json:"heading"`    // the same, empty: Font
	Corners     string      `json:"corners"`    // see choices
	Header      string      `json:"header"`
	Place       string      `json:"place"` // of the logo
	Footer      string      `json:"footer"`
	Logo        *designFile `json:"logo,omitempty"`
	FontFile    *designFile `json:"fontFile,omitempty"`
	HeadingFile *designFile `json:"headingFile,omitempty"`
}

var choices = map[string][]string{
	"corners": {"", "square", "round"},
	"header":  {"", "plain", "color"},
	"place":   {"", "center", "right"},
}

func (d *design) check() error {
	for _, color := range []string{d.Color, d.Second, d.Background} {
		if color != "" && !hexColor.MatchString(color) {
			return errors.New("unknown color")
		}
	}
	known := func(font string, file *designFile) bool {
		return font == "" || fonts[font] != "" || font == "own" && file != nil
	}
	if !known(d.Font, d.FontFile) || !known(d.Heading, d.HeadingFile) {
		return errors.New("unknown font")
	}
	for name, value := range map[string]string{"corners": d.Corners, "header": d.Header, "place": d.Place} {
		if !slices.Contains(choices[name], value) {
			return errors.New("unknown value for " + name)
		}
	}
	for kind, file := range map[string]*designFile{"logo": d.Logo, "font": d.FontFile, "heading": d.HeadingFile} {
		if file != nil && assetTypes[kind][strings.ToLower(filepath.Ext(file.Name))] != file.Type {
			return errors.New("unknown file")
		}
	}
	return nil
}

// designs are all designs and which one is in use, "" for none.
type designs struct {
	Current string   `json:"current"`
	List    []design `json:"list"`
}

// used returns the design in use, or an empty one.
func (all *designs) used() *design {
	for i := range all.List {
		if all.List[i].ID == all.Current {
			return &all.List[i]
		}
	}
	return &design{}
}

type designFile struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Data []byte `json:"data"`
}

func (a *designFile) url() string {
	return "data:" + a.Type + ";base64," + base64.StdEncoding.EncodeToString(a.Data)
}

// Apart from the last one, Windows and macOS have these fonts.
var fonts = map[string]string{
	"Arial": "Arial, Helvetica, sans-serif", "Verdana": "Verdana, sans-serif",
	"Trebuchet MS": `"Trebuchet MS", sans-serif`, "Georgia": "Georgia, serif",
	"Tahoma": "Tahoma, sans-serif", "Times New Roman": `"Times New Roman", Times, serif`,
	"Open Sans": `"Open Sans", sans-serif`, // comes with the H5P core
}

var assetTypes = map[string]map[string]string{
	"logo": {".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".svg": "image/svg+xml"},
	"font": {".woff2": "font/woff2", ".woff": "font/woff", ".ttf": "font/ttf", ".otf": "font/otf"},
}

func init() { assetTypes["heading"] = assetTypes["font"] }

const maxAsset = 5 << 20

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type rgb [3]float64

func parseColor(hex string) rgb {
	n, _ := strconv.ParseUint(hex[1:], 16, 32)
	return rgb{float64(n >> 16 & 255), float64(n >> 8 & 255), float64(n & 255)}
}

func (c rgb) String() string {
	return fmt.Sprintf("#%02x%02x%02x", int(math.Round(c[0])), int(math.Round(c[1])), int(math.Round(c[2])))
}

func (c rgb) mix(other rgb, part float64) rgb {
	for i := range c {
		c[i] += (other[i] - c[i]) * part
	}
	return c
}

// onWhite is the contrast between the color and white, see WCAG 2.
func (c rgb) onWhite() float64 {
	light := 0.0
	for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
		v := c[i] / 255
		if v <= 0.04045 {
			v /= 12.92
		} else {
			v = math.Pow((v+0.055)/1.055, 2.4)
		}
		light += weight * v
	}
	return 1.05 / (light + 0.05)
}

var white, black = rgb{255, 255, 255}, rgb{}

// readable makes the color darker until white text on it can be read.
func readable(c rgb) rgb {
	for range 100 {
		if parseColor(c.String()).onWhite() >= 4.5 {
			break
		}
		c = c.mix(black, 0.03)
	}
	return parseColor(c.String())
}

// Some content types do not use the variables of the core.
//
//go:embed frame/design.css
var fixedColors string

var corners = map[string][3]string{"square": {"0", "0", "0"}, "round": {"1.25rem", "1rem", "0.75rem"}}

// css sets the variables of the H5P core, see h5p-theme-variables.css.
func (d *design) css() template.CSS {
	var out strings.Builder
	set := func(name string, value any) { fmt.Fprintf(&out, "--h5p-theme-%s:%v;", name, value) }
	out.WriteString(":root{")
	if d.Color != "" {
		c := readable(parseColor(d.Color))
		second := c
		if d.Second != "" {
			second = parseColor(d.Second)
		}
		tint := func(part float64) rgb { return white.mix(second, part) }
		for _, name := range []string{"main-cta-base", "main-cta-light", "contrast-cta-white", "focus"} {
			set(name, c)
		}
		set("main-cta-dark", c.mix(black, 0.18))
		set("contrast-cta", white.mix(c, 0.08))
		set("contrast-cta-light", white.mix(c, 0.12))
		set("secondary-cta-base", tint(0.2))
		set("secondary-cta-light", tint(0.1))
		set("secondary-cta-dark", tint(0.32))
		set("secondary-contrast-cta-hover", tint(0.12))
		set("alternative-base", tint(0.12))
		set("alternative-light", tint(0.06))
		set("alternative-dark", tint(0.24))
		set("alternative-darker", tint(0.36))
		set("background", tint(0.03))
		set("stroke-1", tint(0.3))
		set("stroke-2", tint(0.16))
	}
	if r, ok := corners[d.Corners]; ok {
		set("border-radius-large", r[0])
		set("border-radius-medium", r[1])
		set("border-radius-small", r[2])
	}
	text, faces := family(d.Font, d.FontFile, "OpenCourseAuthor Text")
	heading, more := family(d.Heading, d.HeadingFile, "OpenCourseAuthor Heading")
	if text != "" {
		set("font-name", text)
	}
	out.WriteString("}")
	if text != "" {
		fmt.Fprintf(&out, "body,.oca-head,.oca-foot,.h5p-content,.h5p-content button,.h5p-content input,.h5p-content textarea{font-family:%s}", text)
	}
	if heading != "" {
		fmt.Fprintf(&out, ".oca-head,.h5p-content :is(h1,h2,h3,.h5p-question-introduction){--h5p-theme-font-name:%s;font-family:%[1]s}", heading)
	}
	out.WriteString(faces + more)
	if d.Color != "" {
		out.WriteString(fixedColors)
	}
	d.frame(&out)
	return template.CSS(out.String())
}

func family(font string, file *designFile, name string) (list, face string) {
	if font == "own" && file != nil {
		return fmt.Sprintf(`"%s",sans-serif`, name), fmt.Sprintf(`@font-face{font-family:"%s";src:url(%s)}`, name, file.url())
	}
	return fonts[font], ""
}

// frame styles what is around the exercise.
func (d *design) frame(out *strings.Builder) {
	radius := "8px"
	if r, ok := corners[d.Corners]; ok {
		radius = r[0]
	}
	ink := "#14201c"
	if d.Background != "" {
		if parseColor(d.Background).onWhite() > 4.5 {
			ink = "#fff"
		}
		// The exercise stays on white, so that everything in it can be read.
		fmt.Fprintf(out, "body{background:%s}.oca-paper{padding:20px;border-radius:%s;background:#fff}", d.Background, radius)
	}
	justify := map[string]string{"": "flex-start", "center": "center", "right": "flex-end"}[d.Place]
	fmt.Fprintf(out, ".oca-head{display:flex;flex-wrap:wrap;align-items:center;justify-content:%s;gap:10px 18px;margin:0 0 20px;color:%s;font-size:20px;font-weight:600}", justify, ink)
	fmt.Fprintf(out, ".oca-head img{display:block;max-width:220px;max-height:64px}.oca-foot{margin:18px 0 0;color:%s;font-size:14px;text-align:%s}", ink, map[string]string{"": "left", "center": "center", "right": "right"}[d.Place])
	switch d.Header {
	case "plain":
		fmt.Fprintf(out, ".oca-head{padding-bottom:14px;border-bottom:2px solid var(--h5p-theme-main-cta-base,%s)}", ink)
	case "color":
		// The logo gets a white field, because nobody knows its colors.
		fmt.Fprintf(out, ".oca-head{padding:12px 16px;min-height:60px;border-radius:%s;background:var(--h5p-theme-main-cta-base,#006fbf);color:#fff}.oca-head img{max-height:52px;padding:6px 10px;border-radius:calc(%[1]s / 2);background:#fff}", radius)
	}
}

// around is the part of a page that surrounds the exercise.
var around = template.Must(template.New("").Parse(`{{if .Head}}<div class="oca-head">{{if .Logo}}<img src="{{.Logo}}" alt="">{{end}}{{if .Title}}<span>{{.Title}}</span>{{end}}</div>
{{end}}<div class="oca-paper"><div class="h5p-content" data-content-id="1"></div></div>
{{if .Footer}}<p class="oca-foot">{{.Footer}}</p>
{{end}}`))

func (d *design) body(title string) template.HTML {
	var logo template.URL
	if d.Logo != nil {
		logo = template.URL(d.Logo.url())
	}
	if d.Header == "" {
		title = ""
	}
	var out strings.Builder
	around.Execute(&out, map[string]any{"Head": logo != "" || title != "", "Logo": logo, "Title": html.UnescapeString(title), "Footer": d.Footer})
	return template.HTML(out.String())
}

func (s *Server) designFile() string {
	if s.SettingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.SettingsFile), "design.json")
}

func (s *Server) loadDesign() {
	s.designsKept = nil
	file := s.designFile()
	defer lockToRead(file)()
	all, err := readDesigns(file)
	switch {
	case err == nil:
		s.designs = all
	case errors.Is(err, errDamagedDesigns):
		log.Print(err)
		s.designsKept = setAside(file)
	case !errors.Is(err, fs.ErrNotExist):
		// Locked by another program, for example. Saving would replace them.
		log.Print("designs: ", err)
		s.designsKept = fmt.Errorf("the designs could not be read, restart the program: %w", err)
	}
}

var errDamagedDesigns = errors.New("designs: damaged")

func readDesigns(file string) (designs, error) {
	var all designs
	raw, err := os.ReadFile(file)
	if err != nil {
		return all, err
	}
	if err = json.Unmarshal(raw, &all); err == nil && all.List == nil {
		var one design // the first version had a single one
		// A list without any design is not such a file.
		if err = json.Unmarshal(raw, &one); err == nil && !bytes.Contains(raw, []byte(`"list":`)) {
			one.ID, one.Name = "first", "Design"
			all = designs{Current: one.ID, List: []design{one}}
		}
	}
	for i := range all.List {
		if err == nil {
			err = all.List[i].check()
		}
	}
	if err != nil {
		return designs{}, fmt.Errorf("%w: %v", errDamagedDesigns, err)
	}
	return all, nil
}

// setAside keeps a damaged file, somebody may be able to repair it.
func setAside(file string) error {
	folder, name := filepath.Split(file)
	if err := os.Rename(file, folder+freeName(folder, name, ".damaged")); err != nil {
		return fmt.Errorf("%s is damaged and could not be set aside: %w", name, err)
	}
	return nil
}

// lockToRead keeps other windows of the program from writing file while it is
// read, and returns how to unlock it. Where there is no lock, it goes on
// without.
func lockToRead(file string) (unlock func()) {
	unlock, err := lockFile(file + ".lock")
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Print("lock: ", err)
		}
		return func() {}
	}
	return unlock
}

// saveDesigns makes a change to the designs and needs the write lock. Every
// window of the program writes the same file, so the change is made to what is
// in the file now, and only the design in use stays that of this window.
func (s *Server) saveDesigns(change func(all *designs)) error {
	if s.designsKept != nil {
		return s.designsKept
	}
	all := designs{Current: s.designs.Current, List: slices.Clone(s.designs.List)}
	file := s.designFile()
	if file != "" {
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
			log.Print("designs: ", err) // this disk has no locks
		}
		stored, err := readDesigns(file)
		switch {
		case err == nil:
			all.List = stored.List
		case errors.Is(err, errDamagedDesigns):
			log.Print(err)
			if err := setAside(file); err != nil {
				return err
			}
		case !errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("the designs could not be read: %w", err)
		}
	}
	change(&all)
	if all.find(all.Current) < 0 {
		all.Current = "" // another window removed it
	}
	if file != "" {
		raw, err := json.Marshal(all)
		if err != nil {
			return err
		}
		if err := writeWhole(file, raw, 0o600); err != nil {
			return err
		}
	}
	s.designs = all
	return nil
}

func (all *designs) find(id string) int {
	return slices.IndexFunc(all.List, func(d design) bool { return d.ID == id })
}

// edit returns the design to change. seen is how this window knows it, so one
// that another window removed comes back.
func (all *designs) edit(seen design) *design {
	at := all.find(seen.ID)
	if at < 0 {
		at = len(all.List)
		all.List = append(all.List, seen)
	}
	return &all.List[at]
}

// merge changes in d what next changes compared with seen. Everything else
// stays, also what another window changed in the meantime.
func (d *design) merge(seen, next design) {
	for _, f := range []struct {
		to        *string
		seen, now string
	}{
		{&d.Name, seen.Name, next.Name}, {&d.Color, seen.Color, next.Color}, {&d.Second, seen.Second, next.Second},
		{&d.Background, seen.Background, next.Background}, {&d.Font, seen.Font, next.Font}, {&d.Heading, seen.Heading, next.Heading},
		{&d.Corners, seen.Corners, next.Corners}, {&d.Header, seen.Header, next.Header}, {&d.Place, seen.Place, next.Place},
		{&d.Footer, seen.Footer, next.Footer},
	} {
		if f.now != f.seen {
			*f.to = f.now
		}
	}
}

func (a *designFile) same(b *designFile) bool {
	return a == b || a != nil && b != nil && a.Name == b.Name && bytes.Equal(a.Data, b.Data)
}

func (s *Server) writeDesigns(w http.ResponseWriter) {
	list := []any{}
	for _, d := range s.designs.List {
		list = append(list, map[string]string{"id": d.ID, "name": d.Name, "color": d.Color, "second": d.Second, "background": d.Background, "corners": d.Corners, "header": d.Header})
	}
	d := *s.designs.used()
	name := func(file *designFile) string {
		if file == nil {
			return ""
		}
		return file.Name
	}
	files := map[string]string{"logo": name(d.Logo), "font": name(d.FontFile), "heading": name(d.HeadingFile), "picture": "", "readable": d.Color}
	if d.Logo != nil {
		files["picture"] = d.Logo.url()
	}
	if d.Color != "" {
		files["readable"] = readable(parseColor(d.Color)).String()
	}
	d.Logo, d.FontFile, d.HeadingFile = nil, nil, nil
	reply(w, map[string]any{"list": list, "design": d, "files": files})
}

func (s *Server) getDesigns(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	s.writeDesigns(w)
}

// changeDesigns adds, changes, removes or picks a design.
func (s *Server) changeDesigns(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action, ID string
		Design     design
		RemoveLogo bool
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var seen design // as the page knows it
	at := s.designs.find(body.ID)
	if at >= 0 {
		seen = s.designs.List[at]
	}
	next := body.Design
	next.Logo, next.FontFile, next.HeadingFile = nil, nil, nil // only from pickAsset
	var apply func(all *designs)
	var err error
	switch {
	case body.Action == "use" && (at >= 0 || body.ID == ""):
		apply = func(all *designs) { all.Current = body.ID }
	case body.Action == "add":
		next.ID = rand.Text()[:12]
		apply = func(all *designs) { all.List, all.Current = append(all.List, next), next.ID }
		err = next.check()
	case body.Action == "change" && at >= 0:
		next.ID, next.Logo, next.FontFile, next.HeadingFile = seen.ID, seen.Logo, seen.FontFile, seen.HeadingFile
		err = next.check()
		apply = func(all *designs) {
			d := all.edit(seen)
			d.merge(seen, next)
			// A logo that this window has not seen stays.
			if body.RemoveLogo && d.Logo.same(seen.Logo) {
				d.Logo = nil
			}
		}
	case body.Action == "remove" && at >= 0:
		apply = func(all *designs) {
			all.List = slices.DeleteFunc(all.List, func(d design) bool { return d.ID == body.ID })
			all.Current = ""
		}
	default:
		err = errors.New("unknown design or action")
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.saveDesigns(apply); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.writeDesigns(w)
}

// pickAsset lets the user pick the logo or a font file for the design in use.
func (s *Server) pickAsset(w http.ResponseWriter, r *http.Request) {
	var body struct{ Kind string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body)
	types := assetTypes[body.Kind]
	if types == nil || s.AskAsset == nil {
		fail(w, http.StatusNotImplemented, errors.New("files can only be picked in the window"))
		return
	}
	s.mu.RLock()
	id := s.designs.used().ID
	s.mu.RUnlock()
	file, err := s.AskAsset(body.Kind)
	var picked *designFile
	if err == nil && file != "" {
		picked, err = readAsset(file, types)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil && picked != nil {
		at := s.designs.find(id)
		if at < 0 {
			fail(w, http.StatusConflict, errors.New("no design is in use"))
			return
		}
		seen := s.designs.List[at]
		err = s.saveDesigns(func(all *designs) {
			switch d := all.edit(seen); body.Kind {
			case "logo":
				d.Logo = picked
			case "font":
				d.FontFile, d.Font = picked, "own"
			case "heading":
				d.HeadingFile, d.Heading = picked, "own"
			}
		})
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.writeDesigns(w)
}

func readAsset(file string, types map[string]string) (*designFile, error) {
	out := &designFile{Name: filepath.Base(file), Type: types[strings.ToLower(filepath.Ext(file))]}
	if out.Type == "" {
		return nil, errors.New("this kind of file does not fit here: " + filepath.Ext(file))
	}
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxAsset {
		return nil, fmt.Errorf("the file is larger than %d MB", maxAsset>>20)
	}
	out.Data, err = os.ReadFile(file)
	return out, err
}

// AssetEndings returns the file endings for the dialog, for example "*.png;*.jpg".
func AssetEndings(kind string) string {
	var out []string
	for ending := range assetTypes[kind] {
		out = append(out, "*"+ending)
	}
	slices.Sort(out)
	return strings.Join(out, ";")
}

// MediaEndings is the same for files in the exercise, see AskMedia.
func MediaEndings(kind string) string {
	return "*" + strings.Join(uploadTypes[kind], ";*")
}

// PickerEndings turns such endings into what browsers want, for example
// ".png,.jpg".
func PickerEndings(endings string) string {
	return strings.NewReplacer("*", "", ";", ",").Replace(endings)
}
