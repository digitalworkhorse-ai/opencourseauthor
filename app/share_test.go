package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShareDesign(t *testing.T) {
	folder := t.TempDir()
	var picked, offered string
	open := func() *Server {
		s, _ := opened(t)
		s.AskDesign = func(name string) (string, error) { offered = name; return picked, nil }
		return s
	}
	do := func(s *Server, want int, target, body string) string {
		t.Helper()
		w := request(s, "POST", target, body)
		if w.Code != want {
			t.Errorf("%s: %d %s", target, w.Code, w.Body)
		}
		return w.Body.String()
	}
	from, to := open(), open()
	do(from, 409, "/api/design/export", `{}`)
	do(from, 200, "/api/design", `{"action":"add","design":{"name":"A/B: Sales","color":"#0000ff","corners":"round","footer":"Hello"}}`)
	from.designs.List[0].Logo = &designFile{Name: "logo.png", Type: "image/png", Data: []byte("picture")}
	from.designs.List[0].Font = "own"
	from.designs.List[0].FontFile = &designFile{Name: "a.woff2", Type: "font/woff2", Data: []byte("letters")}

	if got := do(from, 200, "/api/design/export", `{}`); !strings.Contains(got, `"file":""`) { // cancelled
		t.Error(got)
	}
	picked = filepath.Join(folder, "sales") // without the ending
	if got := do(from, 200, "/api/design/export", `{}`); !strings.Contains(got, "sales.ocdesign") || offered != "A-B- Sales.ocdesign" {
		t.Error(got, offered)
	}
	picked = ""
	do(to, 200, "/api/design/import", `{}`)
	if len(to.designs.List) != 0 {
		t.Error("something was added after cancelling")
	}
	picked = filepath.Join(folder, "sales.ocdesign")
	do(to, 200, "/api/design/import", `{}`)
	do(to, 200, "/api/design/import", `{}`)
	if len(to.designs.List) != 2 || to.designs.List[0].Name != "A/B: Sales" || to.designs.used().Name != "A/B: Sales 2" {
		t.Fatalf("%+v", to.designs)
	}
	got, want := to.designs.used(), from.designs.used()
	if got.css() != want.css() || got.body("Title") != want.body("Title") || got.ID == want.ID {
		t.Error("the design looks different after passing it on")
	}

	raw, _ := os.ReadFile(picked)
	for name, change := range map[string][2]string{
		"color":   {"#0000ff", "red;}</style>"},
		"type":    {"image/png", "text/html"},
		"font":    {`"font":"own"`, `"font":"x}"`},
		"corners": {`"round"`, `"0}"`},
		"format":  {designFormat, "something else"},
		"version": {`"version":1`, `"version":2`},
		"footer":  {"Hello", strings.Repeat("x", maxDesignText+1)},
		"json":    {"{", "["},
	} {
		bad := strings.Replace(string(raw), change[0], change[1], 1)
		if bad == string(raw) {
			t.Fatal(name, "changes nothing")
		}
		picked = filepath.Join(folder, name+".ocdesign")
		os.WriteFile(picked, []byte(bad), 0o600)
		text := do(to, 422, "/api/design/import", `{}`)
		if newer := strings.Contains(text, to.Texts().Dialogs["newerDesign"]); newer != (name == "version") {
			t.Errorf("%s: %s", name, text)
		}
	}
	if len(to.designs.List) != 2 {
		t.Error("a bad design was added")
	}
}
