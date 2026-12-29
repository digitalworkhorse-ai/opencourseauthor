package app

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// design is the look of a company. It belongs to the computer and not to an
// exercise, because an .h5p file has no place for it.
type design struct {
	Color    string      `json:"color,omitempty"` // "#1a2b3c", empty: as in H5P
	Font     string      `json:"font,omitempty"`  // one of fonts, "own" or empty
	Logo     *designFile `json:"logo,omitempty"`
	FontFile *designFile `json:"fontFile,omitempty"`
}

type designFile struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Data []byte `json:"data"`
}

func (a *designFile) url() string {
	return "data:" + a.Type + ";base64," + base64.StdEncoding.EncodeToString(a.Data)
}

// Fonts that Windows and macOS have.
var fonts = map[string]string{
	"Arial": "Arial, Helvetica, sans-serif", "Verdana": "Verdana, sans-serif",
	"Trebuchet MS": `"Trebuchet MS", sans-serif`, "Georgia": "Georgia, serif",
}

var assetTypes = map[string]map[string]string{
	"logo": {".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".svg": "image/svg+xml"},
	"font": {".woff2": "font/woff2", ".woff": "font/woff", ".ttf": "font/ttf", ".otf": "font/otf"},
}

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

// css sets the variables of the H5P core, see h5p-theme-variables.css.
func (d *design) css() template.CSS {
	var out strings.Builder
	set := func(name string, value any) { fmt.Fprintf(&out, "--h5p-theme-%s:%v;", name, value) }
	out.WriteString(":root{")
	if d.Color != "" {
		c := readable(parseColor(d.Color))
		tint := func(part float64) rgb { return white.mix(c, part) }
		for _, name := range []string{"main-cta-base", "main-cta-light", "contrast-cta-white", "focus"} {
			set(name, c)
		}
		set("main-cta-dark", c.mix(black, 0.18))
		set("contrast-cta", tint(0.08))
		set("contrast-cta-light", tint(0.12))
		set("secondary-cta-base", tint(0.13))
		set("secondary-cta-light", tint(0.06))
		set("secondary-cta-dark", tint(0.22))
		set("secondary-contrast-cta-hover", tint(0.08))
		set("alternative-base", tint(0.06))
		set("alternative-light", tint(0.03))
		set("alternative-dark", tint(0.15))
		set("alternative-darker", tint(0.24))
		set("background", tint(0.02))
		set("stroke-1", tint(0.2))
		set("stroke-2", tint(0.1))
	}
	font := fonts[d.Font]
	if d.Font == "own" && d.FontFile != nil {
		font = `"OpenCourseAuthor", sans-serif`
	}
	if font != "" {
		set("font-name", font)
	}
	out.WriteString("}")
	if font != "" {
		fmt.Fprintf(&out, ".h5p-content,.h5p-content button,.h5p-content input,.h5p-content textarea{font-family:%s}", font)
	}
	if d.Font == "own" && d.FontFile != nil {
		fmt.Fprintf(&out, `@font-face{font-family:"OpenCourseAuthor";src:url(%s)}`, d.FontFile.url())
	}
	out.WriteString(".oca-logo{display:block;max-width:220px;max-height:64px;margin:0 0 20px}")
	return template.CSS(out.String())
}

func (d *design) logoURL() template.URL {
	if d.Logo == nil {
		return ""
	}
	return template.URL(d.Logo.url())
}

func (s *Server) designFile() string {
	if s.SettingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.SettingsFile), "design.json")
}

func (s *Server) loadDesign() {
	var d design
	raw, err := os.ReadFile(s.designFile())
	if err != nil || json.Unmarshal(raw, &d) != nil {
		return // like settings, damaged ones are no reason to fail
	}
	if d.Color != "" && !hexColor.MatchString(d.Color) {
		d.Color = ""
	}
	for kind, a := range map[string]*designFile{"logo": d.Logo, "font": d.FontFile} {
		if a != nil && assetTypes[kind][strings.ToLower(filepath.Ext(a.Name))] != a.Type {
			return
		}
	}
	s.design = d
}

// saveDesign needs the write lock.
func (s *Server) saveDesign(d design) error {
	if file := s.designFile(); file != "" {
		raw, err := json.Marshal(d)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(file, raw, 0o600); err != nil {
			return err
		}
	}
	s.design = d
	return nil
}

func (s *Server) writeDesign(w http.ResponseWriter) {
	d := s.design
	result := map[string]any{"color": d.Color, "font": d.Font, "used": d.Color, "logo": "", "fontFile": ""}
	if d.Color != "" {
		result["used"] = readable(parseColor(d.Color)).String()
	}
	if d.Logo != nil {
		result["logo"] = d.Logo.Name
	}
	if d.FontFile != nil {
		result["fontFile"] = d.FontFile.Name
	}
	reply(w, result)
}

func (s *Server) getDesign(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	s.writeDesign(w)
}

func (s *Server) setDesign(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Color, Font string
		Logo        bool // keep it
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.design
	known := body.Font == "" || fonts[body.Font] != "" || body.Font == "own" && d.FontFile != nil
	if body.Color != "" && !hexColor.MatchString(body.Color) || !known {
		fail(w, http.StatusBadRequest, errors.New("unknown color or font"))
		return
	}
	d.Color, d.Font = strings.ToLower(body.Color), body.Font
	if !body.Logo {
		d.Logo = nil
	}
	if err := s.saveDesign(d); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.writeDesign(w)
}

// pickAsset lets the user pick the logo or a font file.
func (s *Server) pickAsset(w http.ResponseWriter, r *http.Request) {
	var body struct{ Kind string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body)
	types := assetTypes[body.Kind]
	if types == nil || s.AskAsset == nil {
		fail(w, http.StatusNotImplemented, errors.New("files can only be picked in the window"))
		return
	}
	file, err := s.AskAsset(body.Kind)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if file != "" {
		d := s.design
		a := &designFile{Name: filepath.Base(file), Type: types[strings.ToLower(filepath.Ext(file))]}
		info, err := os.Stat(file)
		switch {
		case err != nil:
		case a.Type == "":
			err = errors.New("this kind of file does not fit here: " + filepath.Ext(file))
		case info.Size() > maxAsset:
			err = fmt.Errorf("the file is larger than %d MB", maxAsset>>20)
		default:
			a.Data, err = os.ReadFile(file)
		}
		if err == nil {
			if body.Kind == "logo" {
				d.Logo = a
			} else {
				d.FontFile, d.Font = a, "own"
			}
			err = s.saveDesign(d)
		}
		if err != nil {
			fail(w, http.StatusUnprocessableEntity, err)
			return
		}
	}
	s.writeDesign(w)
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
