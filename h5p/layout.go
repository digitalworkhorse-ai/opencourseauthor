package h5p

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strings"
)

// Presentations and videos keep the place of every part, but their form does
// not tell so. An assistant cannot know it, therefore new parts get a place here.

type box struct{ x, y, width, height float64 }

func boxOf(value any) (box, bool) {
	object, _ := value.(map[string]any)
	var b box
	for name, target := range map[string]*float64{"x": &b.x, "y": &b.y, "width": &b.width, "height": &b.height} {
		switch n := object[name].(type) {
		case json.Number:
			*target, _ = n.Float64()
		case float64:
			*target = n
		default:
			return box{}, false
		}
	}
	return b, b.width > 0 && b.height > 0
}

// place walks through the content and gives a place to every part without one.
func (c *changer) place(lib *Library, content any) error {
	type spot struct {
		path []any
		kind string
		at   any
	}
	var spots []spot
	var walk func(value any, path []any)
	walk = func(value any, path []any) {
		switch v := value.(type) {
		case []any:
			for i, item := range v {
				walk(item, append(slices.Clone(path), i))
			}
		case map[string]any:
			if name, ok := v["library"].(string); ok {
				kind, _, _ := strings.Cut(name, " ")
				spots = append(spots, spot{append(slices.Clone(path), "params"), kind, v["params"]})
			}
			for name, item := range v {
				walk(item, append(slices.Clone(path), name))
			}
		}
	}
	spots = append(spots, spot{nil, lib.MachineName, content})
	walk(content, nil)
	for _, s := range spots {
		var err error
		switch s.kind {
		case "H5P.CoursePresentation":
			slides, _ := dig(s.at, "presentation", "slides").([]any)
			for i, slide := range slides {
				elements, _ := dig(slide, "elements").([]any)
				for n, b := range placed(elements) {
					err = c.setBox(append(slices.Clone(s.path), "presentation", "slides", i, "elements", n), b)
					if err != nil {
						return err
					}
				}
			}
		case "H5P.ImageHotspots":
			spots, _ := dig(s.at, "hotspots").([]any)
			for i, spot := range spots {
				if dig(spot, "position", "x") != nil {
					continue
				}
				// Rows on the picture. Somebody has to move them.
				columns := int(math.Ceil(math.Sqrt(float64(len(spots)))))
				rows := (len(spots) + columns - 1) / columns
				at := map[string]any{"x": math.Round(float64(i%columns+1) / float64(columns+1) * 100), "y": math.Round(float64(i/columns+1) / float64(rows+1) * 100), "legacyPositioning": false}
				if err = c.set(append(slices.Clone(s.path), "hotspots", i, "position"), at); err != nil {
					return err
				}
			}
		case "H5P.InteractiveVideo":
			points, _ := dig(s.at, "interactiveVideo", "assets", "interactions").([]any)
			for i, point := range points {
				if _, ok := boxOf(point); ok {
					continue
				}
				// Questions cover the video, a note is a box at the top.
				b := box{0, 0, 40, 22.5}
				if name, _ := dig(point, "action", "library").(string); strings.HasPrefix(name, "H5P.Text ") {
					b = box{5, 8, 36, 6}
				}
				path := append(slices.Clone(s.path), "interactiveVideo", "assets", "interactions", i)
				if err = c.setBox(path, b); err == nil {
					err = c.set(append(slices.Clone(path), "displayType"), "poster")
				}
				if err == nil {
					err = c.set(append(slices.Clone(path), "pause"), true)
				}
				if err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (c *changer) setBox(path []any, b box) error {
	for name, n := range map[string]float64{"x": b.x, "y": b.y, "width": b.width, "height": b.height} {
		if err := c.set(append(slices.Clone(path), name), math.Round(n*1000)/1000); err != nil {
			return err
		}
	}
	return nil
}

func dig(value any, names ...string) any {
	for _, name := range names {
		object, _ := value.(map[string]any)
		value = object[name]
	}
	return value
}

// placed returns the new places by number of the element. If the others are
// where arrange would put them, all are arranged again. Otherwise somebody laid
// out the slide by hand, and new parts go where there is room.
func placed(elements []any) map[int]box {
	var known []any
	var taken []box
	for _, e := range elements {
		if b, ok := boxOf(e); ok {
			known = append(known, e)
			taken = append(taken, b)
		}
	}
	if len(known) == len(elements) {
		return nil
	}
	tidy := true
	for i, b := range arrange(known) {
		t := taken[i]
		tidy = tidy && math.Abs(b.x-t.x)+math.Abs(b.y-t.y)+math.Abs(b.width-t.width)+math.Abs(b.height-t.height) < 0.4
	}
	places := map[int]box{}
	if tidy {
		for i, b := range arrange(elements) {
			places[i] = b
		}
		return places
	}
	for i, e := range elements {
		if _, ok := boxOf(e); !ok {
			b := freeBox(taken)
			taken = append(taken, b)
			places[i] = b
		}
	}
	return places
}

var onlyHeading = regexp.MustCompile(`^\s*<h([1-4])[^>]*>[^<]*</h[1-4]>\s*$`)

// arrange puts a heading at the top, and below it one thing in full width or
// two in each row. It is the same as arrange in app/ui/slides.js.
func arrange(elements []any) []box {
	top := slices.IndexFunc(elements, func(e any) bool {
		name, _ := dig(e, "action", "library").(string)
		text, _ := dig(e, "action", "params", "text").(string)
		return strings.HasPrefix(name, "H5P.AdvancedText ") && onlyHeading.MatchString(text)
	})
	rest, from := len(elements), 6.0
	if top >= 0 {
		rest, from = rest-1, 22
	}
	rows := math.Ceil(float64(rest) / 2)
	height := (94 - from - 3*(rows-1)) / rows
	boxes := make([]box, len(elements))
	n := 0
	for i, e := range elements {
		if i == top {
			boxes[i] = box{4, 6, 92, 14}
			if rest == 0 {
				boxes[i] = box{8, 40, 84, 20}
			}
			continue
		}
		b := box{4, from, 92, height}
		if rest > 1 {
			b = box{4, from + float64(n/2)*(height+3), 44.5, height}
			if n%2 == 1 {
				b.x = 51.5
			}
		}
		n++
		if name, _ := dig(e, "action", "library").(string); strings.HasPrefix(name, "H5P.Image ") {
			// A picture keeps its shape. Slides are about twice as wide as high.
			file := dig(e, "action", "params", "file")
			w, _ := dig(file, "width").(json.Number)
			h, _ := dig(file, "height").(json.Number)
			fw, _ := w.Float64()
			fh, _ := h.Float64()
			if fw > 0 && fh > 0 {
				shape := fw / fh / 2
				width := min(b.width, b.height*shape)
				b = box{b.x + (b.width-width)/2, b.y, width, width / shape}
			}
		}
		boxes[i] = b
	}
	return boxes
}

func freeBox(taken []box) box {
	for _, size := range [][2]float64{{92, 60}, {44, 60}, {92, 30}, {44, 40}, {30, 30}, {20, 20}} {
		for y := 4.0; y+size[1] <= 96; y += 4 {
			for x := 4.0; x+size[0] <= 96; x += 4 {
				if !slices.ContainsFunc(taken, func(b box) bool {
					return x < b.x+b.width && b.x < x+size[0] && y < b.y+b.height && b.y < y+size[1]
				}) {
					return box{x, y, size[0], size[1]}
				}
			}
		}
	}
	return box{28, 28, 44, 44}
}
