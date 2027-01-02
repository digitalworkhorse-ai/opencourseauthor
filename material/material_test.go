package material

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func pack(t *testing.T, files map[string]string) []byte {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for name, text := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(text))
	}
	z.Close()
	return out.Bytes()
}

func TestRead(t *testing.T) {
	folder := t.TempDir()
	write := func(name string, raw []byte) {
		os.MkdirAll(filepath.Dir(filepath.Join(folder, name)), 0o700)
		if err := os.WriteFile(filepath.Join(folder, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"fire.pdf", "fire.docx"} {
		raw, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		write(name, raw)
	}
	slide := func(text string) string {
		return `<p:sld xmlns:p="p" xmlns:a="a"><a:p><a:r><a:t>` + text + `</a:t></a:r></a:p></p:sld>`
	}
	write("deep/talk.pptx", pack(t, map[string]string{
		"ppt/presentation.xml":            `<p:presentation xmlns:p="p" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><p:sldIdLst><p:sldId id="1" r:id="b"/><p:sldId id="2" r:id="a"/></p:sldIdLst></p:presentation>`,
		"ppt/_rels/presentation.xml.rels": `<Relationships><Relationship Id="a" Target="slides/slide1.xml"/><Relationship Id="b" Target="slides/slide2.xml"/></Relationships>`,
		"ppt/slides/slide1.xml":           slide("Second &amp; last"), "ppt/slides/slide2.xml": slide("First"),
	}))
	write("open.odt", pack(t, map[string]string{"content.xml": `<d xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0"><text:h>Title</text:h><text:p>Some <text:span>words</text:span></text:p></d>`}))
	write("old.txt", []byte("Gr\xfc\xdfe\r\n\r\n  aus   Bremen"))
	write("broken.pdf", []byte("%PDF-1.4 nothing"))
	write(".hidden/secret.txt", []byte("x"))
	write("~$fire.docx", []byte("x"))
	write("cat.JPG", []byte("x"))
	write("program.exe", []byte("x"))

	files, err := Find(folder)
	if err != nil || len(files) != 7 {
		t.Fatal(files, err)
	}
	want := map[string][]Page{
		"talk.pptx": {{1, "First"}, {2, "Second & last"}}, "open.odt": {{0, "Title\nSome words"}}, "old.txt": {{0, "Grüße\naus Bremen"}},
	}
	var reader Reader
	for _, file := range files {
		name := filepath.Base(file.Path)
		if file.Kind != Document {
			continue
		}
		pages, err := reader.Pages(file)
		switch {
		case name == "broken.pdf":
			if err == nil {
				t.Error("a broken PDF has text")
			}
		case strings.HasPrefix(name, "fire."):
			if err != nil || len(pages) != 1 || !strings.Contains(pages[0].Text, "Feuerlöscher müssen alle zwei Jahre geprüft werden.") {
				t.Errorf("%s: %v %v", name, pages, err)
			}
		case err != nil || len(pages) != len(want[name]):
			t.Errorf("%s: %v %v", name, pages, err)
		default:
			for i := range pages {
				if pages[i] != want[name][i] {
					t.Errorf("%s: %v", name, pages[i])
				}
			}
		}
	}
}

func TestChoose(t *testing.T) {
	var all []Passage
	for i := range 40 {
		text := strings.Repeat("Allgemeines zur Arbeit im Betrieb. ", 60)
		if i == 20 {
			text += "Der Feuerlöscher hängt am Ausgang."
		}
		all = append(all, Split("Skript.pdf", Page{i + 1, text})...)
	}
	list := Choose(all, "Fragen zu Feuerlöschern", "", 6000)
	if len(list) == 0 || len(list) == len(all) || !strings.Contains(list[len(list)-1].Text+list[0].Text+list[len(list)/2].Text, "Feuerlöscher") {
		t.Error(list)
	}
	if parts := Split("a", Page{1, strings.Repeat("ü", 5000)}); len(parts) < 4 || strings.Contains(parts[0].Text, "\uFFFD") {
		t.Error("letters are cut in half")
	}
	if got := Numbers([]int{7, 3, 5, 6, 6, 9, 10}); got != "3, 5–7, 9, 10" {
		t.Error(got)
	}
}

// Every document has a part, short ones are whole, and what does not fit at all
// is named.
func TestShare(t *testing.T) {
	document := func(name string, pages int) []Passage {
		var list []Passage
		for i := range pages {
			list = append(list, Split(name, Page{i + 1, strings.Repeat("Löschdecke über die Flamme. ", 80)})...)
		}
		return list
	}
	documents := [][]Passage{document("long", 100), document("short", 1), document("longer", 200)}
	list, partly, left := Share(documents, 30000)
	got := map[string]int{}
	total := 0
	for _, p := range list {
		got[p.File] += len(p.Text)
		total += len(p.Text)
		if !utf8.ValidString(p.Text) {
			t.Fatal("cut inside a letter")
		}
	}
	short := len(documents[1][0].Text)
	if total > 30000 || got["short"] < short || got["long"] < 13000 || got["longer"] < 13000 || !slices.Equal(partly, []int{0, 2}) || len(left) != 0 {
		t.Error(total, got, partly, left)
	}
	if len(Choose(list, "Flamme", "", 30000)) != len(list) {
		t.Error("they would be chosen again")
	}

	// More documents than can have a part.
	many := make([][]Passage, 60)
	for i := range many {
		many[i] = document(strconv.Itoa(i), 2)
	}
	list, partly, left = Share(many, 30000)
	names := map[string]bool{}
	for _, p := range list {
		names[p.File] = true
	}
	if len(left) == 0 || len(names)+len(left) != 60 || len(partly) != len(names) || names[strconv.Itoa(left[0])] {
		t.Error(len(names), len(partly), len(left))
	}
}
