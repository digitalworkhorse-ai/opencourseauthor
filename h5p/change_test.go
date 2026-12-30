package h5p_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"
)

func realTypes(t *testing.T) h5p.Libraries {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(h5passets.ContentTypes), int64(len(h5passets.ContentTypes)))
	if err != nil {
		t.Fatal(err)
	}
	all, err := h5p.ReadLibraries(archive.File)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func newest(t *testing.T, all h5p.Libraries, name string) *h5p.Library {
	t.Helper()
	for _, lib := range all.Newest() {
		if lib.MachineName == name {
			return lib
		}
	}
	t.Fatal("no " + name)
	return nil
}

func set(path, value string) h5p.Step {
	return h5p.Step{Op: "set", Path: path, Value: json.RawMessage(value)}
}

func TestChange(t *testing.T) {
	all := realTypes(t)
	lib := newest(t, all, "H5P.QuestionSet")
	content, err := lib.Defaults("de")
	if err != nil {
		t.Fatal(err)
	}
	question := func(text string) string {
		return `{"library":"H5P.MultiChoice","params":{"question":"` + text + `","answers":[{"text":"<p onclick=\"x()\">A</p>","correct":true},{"text":"B","correct":false}]}}`
	}
	next, err := lib.Change(content, []h5p.Step{
		set("questions", "["+question("<p>One <script>alert(1)</script></p>")+"]"),
		{Op: "insert", Path: "questions/-", Value: json.RawMessage(question("Two"))},
		{Op: "insert", Path: "questions/0", Value: json.RawMessage(question("Zero"))},
		{Op: "remove", Path: "questions/2"},
		set("questions/1/params/answers/1/text", `"C & D <b"`),
		set("introPage/title", `"A \"title\""`),
	}, "de", all)
	if err != nil {
		t.Fatal(err)
	}
	got := string(next)
	for _, want := range []string{`"question":"Zero"`, `<p>One alert(1)</p>`, `C & D &lt;b`, `"title":"A \"title\""`, `"subContentId"`, `"checkAnswerButton":"Überprüfen"`} {
		if !strings.Contains(got, want) {
			t.Errorf("%s is missing", want)
		}
	}
	for _, bad := range []string{"onclick", "<script", "Two"} {
		if strings.Contains(got, bad) {
			t.Errorf("%s is there", bad)
		}
	}
	for name, step := range map[string]h5p.Step{
		"field":     set("nothing", `1`),
		"inner":     set("questions/0/params/nothing", `1`),
		"kind":      set("passPercentage", `"many"`),
		"range":     set("passPercentage", `101`),
		"position":  {Op: "remove", Path: "questions/9"},
		"library":   {Op: "insert", Path: "questions/0", Value: json.RawMessage(`{"library":"H5P.Nothing"}`)},
		"file":      set("introPage/backgroundImage", `{"path":"https://evil.example/a.png","mime":"image/png"}`),
		"choice":    set("progressType", `"evil"`),
		"no answer": set("questions/0/params/answers", `[{"text":"A","correct":false},{"text":"B","correct":false}]`),
		"json":      set("passPercentage", `{`),
		"operation": {Op: "drop", Path: "questions/0"},
	} {
		if _, err := lib.Change(next, []h5p.Step{step}, "de", all); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestChangeKeepsLists(t *testing.T) {
	all := realTypes(t)
	lib := newest(t, all, "H5P.Column")
	content, _ := lib.Defaults("de")
	list := "<ul><li>One</li><li>Two <strong>big</strong></li></ul>"
	next, err := lib.Change(content, []h5p.Step{set("content", `[{"content":{"library":"H5P.AdvancedText","params":{"text":"`+list+`"}}}]`)}, "de", all)
	if err != nil || !strings.Contains(string(next), list) {
		t.Error(string(next), err)
	}
}

func TestChangeKeepsMedia(t *testing.T) {
	all := realTypes(t)
	lib := newest(t, all, "H5P.Audio")
	content := []byte(`{"files":[{"path":"audios/a.mp3","mime":"audio/mp3","copyright":{"license":"U"}}]}`)
	brief, err := lib.Brief(content, all)
	if err != nil || !strings.Contains(string(brief), `"files":[{"path":"audios/a.mp3"}]`) {
		t.Fatal(string(brief), err)
	}
	next, err := lib.Change(content, []h5p.Step{set("files", `[{"path":"audios/a.mp3"}]`)}, "de", all)
	if err != nil || !strings.Contains(string(next), `"license":"U"`) {
		t.Error(string(next), err)
	}
	if _, err := lib.Change(content, []h5p.Step{set("files", `[{"path":"https://evil.example/a.mp3","mime":"audio/mp3"}]`)}, "de", all); err == nil {
		t.Error("a new address was accepted")
	}
}

// Every content type must give an outline, and its own defaults must fit.
func TestChangeEveryType(t *testing.T) {
	all := realTypes(t)
	for name, lib := range all.Newest() {
		outline := lib.Outline(all)
		content, err := lib.Defaults("de")
		if err != nil {
			continue // it has no form
		}
		if !strings.Contains(outline, name) {
			t.Errorf("%s: no outline", name)
		}
		if _, err := lib.Brief(content, all); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if same, err := lib.Change(content, nil, "de", all); err != nil || string(same) != string(content) {
			t.Errorf("%s: %v", name, err)
		}
		// What the assistant reads it may also write.
		brief, _ := lib.Brief(content, all)
		var fields map[string]json.RawMessage
		json.Unmarshal(brief, &fields)
		for field, value := range fields {
			if string(value) == "[]" { // may be too short
				continue
			}
			if _, err := lib.Change(content, []h5p.Step{set(field, string(value))}, "de", all); err != nil {
				t.Errorf("%s %s: %v", name, field, err)
			}
		}
	}
}

func TestChangeFindsPlaces(t *testing.T) {
	all := realTypes(t)
	lib := newest(t, all, "H5P.CoursePresentation")
	content, _ := lib.Defaults("de")
	text := func(html string) string {
		return `{"action":{"library":"H5P.AdvancedText","params":{"text":"` + html + `"}}}`
	}
	next, err := lib.Change(content, []h5p.Step{set("presentation/slides", `[{"elements":[`+text("<h2>Top</h2>")+`,`+text("<p>One</p>")+`]}]`)}, "de", all)
	if err != nil {
		t.Fatal(err)
	}
	places := func(raw []byte) (boxes [][4]float64) {
		var c struct {
			Presentation struct {
				Slides []struct {
					Elements []struct{ X, Y, Width, Height float64 }
				}
			}
		}
		json.Unmarshal(raw, &c)
		for _, e := range c.Presentation.Slides[0].Elements {
			boxes = append(boxes, [4]float64{e.X, e.Y, e.Width, e.Height})
		}
		return boxes
	}
	if got := places(next); got[0] != [4]float64{4, 6, 92, 14} || got[1] != [4]float64{4, 22, 92, 72} {
		t.Error(got)
	}
	// A third one makes room on a tidy slide.
	next, err = lib.Change(next, []h5p.Step{{Op: "insert", Path: "presentation/slides/0/elements/-", Value: json.RawMessage(text("<p>Two</p>"))}}, "de", all)
	if got := places(next); err != nil || got[1][2] != 44.5 || got[2][0] != 51.5 {
		t.Error(got, err)
	}
	// What somebody placed by hand stays.
	moved := strings.Replace(string(next), `"x":51.5`, `"x":60`, 1)
	next, err = lib.Change([]byte(moved), []h5p.Step{{Op: "insert", Path: "presentation/slides/0/elements/-", Value: json.RawMessage(text("<p>Three</p>"))}}, "de", all)
	if got := places(next); err != nil || got[2][0] != 60 || got[3][2] == 0 {
		t.Error(got, err)
	}
	if _, err := lib.Change(next, []h5p.Step{{Op: "insert", Path: "presentation/slides/0/elements/-", Value: json.RawMessage(`{"action":{"library":"H5P.Image","params":{}}}`)}}, "de", all); err == nil {
		t.Error("a picture without a file was accepted")
	}
}

func TestChangePictures(t *testing.T) {
	all := realTypes(t)
	file := map[string]any{"path": "images/a.png", "mime": "image/png", "width": 8, "height": 8}
	video := map[string]any{"path": "videos/a.mp4", "mime": "video/mp4"}
	picture, _ := json.Marshal(file)
	film, _ := json.Marshal(video)
	for _, c := range []struct{ kind, path, good, bad string }{
		{"MemoryGame", "cards", `[{"image":` + string(picture) + `,"imageAlt":"A"},{"image":` + string(picture) + `,"imageAlt":"B"}]`, `[{"imageAlt":"A"},{"imageAlt":"B"}]`},
		{"ImagePair", "cards", `[{"image":` + string(picture) + `,"match":` + string(picture) + `},{"image":` + string(picture) + `,"match":` + string(picture) + `}]`, `[{"imageAlt":"A"},{"imageAlt":"B"}]`},
		{"ImageSequencing", "sequenceImages", `[{"image":` + string(picture) + `,"imageDescription":"A"},{"image":` + string(picture) + `,"imageDescription":"B"},{"image":` + string(picture) + `,"imageDescription":"C"}]`, `[{"imageDescription":"A"},{"imageDescription":"B"},{"imageDescription":"C"}]`},
		{"InteractiveVideo", "interactiveVideo/video/files", `[` + string(film) + `]`, `[{"path":"videos/other.mp4","mime":"video/mp4"}]`},
	} {
		lib := newest(t, all, "H5P."+c.kind)
		content, _ := lib.Defaults("de")
		if _, err := lib.Change(content, []h5p.Step{set(c.path, c.good)}, "de", all, file, video); err != nil {
			t.Errorf("%s: %v", c.kind, err)
		}
		if _, err := lib.Change(content, []h5p.Step{set(c.path, c.bad)}, "de", all, file, video); err == nil {
			t.Errorf("%s: accepted without a file", c.kind)
		}
	}
	lib := newest(t, all, "H5P.ImageHotspots")
	content, _ := lib.Defaults("de")
	spot := `{"header":"A","content":[{"library":"H5P.Text","params":{"text":"<p>A</p>"}}]}`
	next, err := lib.Change(content, []h5p.Step{set("image", string(picture)), set("hotspots", "["+spot+","+spot+","+spot+"]")}, "de", all, file)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Hotspots []struct{ Position struct{ X, Y float64 } }
	}
	json.Unmarshal(next, &got)
	seen := map[[2]float64]bool{}
	for _, h := range got.Hotspots {
		if h.Position.X <= 0 || h.Position.X >= 100 || h.Position.Y <= 0 || h.Position.Y >= 100 {
			t.Error(h)
		}
		seen[[2]float64{h.Position.X, h.Position.Y}] = true
	}
	if len(seen) != 3 {
		t.Error("points lie on top of each other", string(next))
	}
}
