package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecent(t *testing.T) {
	s, _ := opened(t)
	folder := t.TempDir()
	s.Recent, s.SettingsFile = true, filepath.Join(folder, "settings.json")
	raw, err := os.ReadFile(s.pkg.Path())
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "b"} {
		file := filepath.Join(folder, name+".h5p")
		os.WriteFile(file, raw, 0o600)
		files = append(files, file)
		if err := s.Open(file); err != nil {
			t.Fatal(err)
		}
	}
	list := func() (out struct{ Files []recentFile }) {
		answer := request(s, "GET", "/api/recent", "")
		if strings.Contains(answer.Body.String(), folder) {
			t.Error("the page learns a path")
		}
		json.Unmarshal(answer.Body.Bytes(), &out)
		return out
	}
	names := ""
	for _, file := range list().Files {
		names += strings.TrimSuffix(file.Name, ".h5p")
	}
	if names != "bgfedc" {
		t.Error(names)
	}
	os.Remove(files[6])
	last := list().Files
	if len(last) != 5 || last[1].Name != "f.h5p" {
		t.Fatal(last)
	}
	s.MayDiscard = func() bool { return false }
	request(s, "POST", "/api/recent", `{"id":"`+last[1].ID+`"}`)
	if filepath.Base(s.pkg.Path()) != "b.h5p" {
		t.Error("opened without asking")
	}
	s.MayDiscard = nil
	request(s, "POST", "/api/recent", `{"id":"`+last[1].ID+`"}`)
	if filepath.Base(s.pkg.Path()) != "f.h5p" {
		t.Error(s.pkg.Path())
	}
	if code := request(s, "POST", "/api/recent", `{"id":"/etc/hosts"}`).Code; code != http.StatusNotFound {
		t.Error(code)
	}
	request(s, "POST", "/api/recent", `{"forget":true}`)
	if len(list().Files) != 0 {
		t.Error("not forgotten")
	}
}

func TestDropped(t *testing.T) {
	s, _ := opened(t)
	raw, _ := os.ReadFile(s.pkg.Path())
	send := func(path, body string) *httptest.ResponseRecorder { return request(s, "POST", path, body) }
	if code := send("/api/drop?name=a.exe", "x").Code; code != http.StatusUnsupportedMediaType {
		t.Error(code)
	}
	if code := send("/api/drop?name=a.png", "no picture").Code; code != http.StatusUnprocessableEntity {
		t.Error(code)
	}
	if answer := send("/api/drop?name=Song.MP3", string(mediaFixture(t, "silence.mp3"))); !strings.Contains(answer.Body.String(), `"path":"audios/`) {
		t.Error(answer.Body)
	}
	if code := send("/api/drop/open?name=a.h5p", "broken").Code; code != http.StatusUnprocessableEntity || s.pkg.Path() == "" {
		t.Error(code)
	}
	var state struct {
		File         string
		Fresh, Dirty bool
	}
	json.Unmarshal(send("/api/drop/open?name=..%2FMy+quiz.h5p", string(raw)).Body.Bytes(), &state)
	if state.File != "My quiz.h5p" || state.Fresh || state.Dirty || s.pkg.Path() != "" {
		t.Error(state, s.pkg.Path())
	}
	// It is saved where the user says.
	target := filepath.Join(t.TempDir(), "copy.h5p")
	s.AskTarget = func(string) (string, error) { return target, nil }
	if answer := send("/api/save", "{}"); answer.Code != http.StatusOK || s.pkg.Path() != target {
		t.Error(answer.Body)
	}
}

func TestPickMedia(t *testing.T) {
	s, _ := opened(t)
	folder := t.TempDir()
	one, two := filepath.Join(folder, "1.mp3"), filepath.Join(folder, "2.wav")
	os.WriteFile(one, mediaFixture(t, "silence.mp3"), 0o600)
	os.WriteFile(two, mediaWAV(), 0o600)
	files := []string{one, two}
	s.AskMedia = func(kind string, many bool) ([]string, error) { return files, nil }
	var out struct{ Files []struct{ Path string } }
	json.Unmarshal(request(s, "POST", "/api/media", `{"kind":"audio","many":true}`).Body.Bytes(), &out)
	if len(out.Files) != 2 || !strings.HasSuffix(out.Files[1].Path, ".wav") {
		t.Error(out)
	}
	if code := request(s, "POST", "/api/media", `{"kind":"image"}`).Code; code != http.StatusUnprocessableEntity {
		t.Error(code) // a recording is no picture
	}
	files = nil
	if answer := request(s, "POST", "/api/media", `{"kind":"image"}`); !strings.Contains(answer.Body.String(), `"files":[]`) {
		t.Error(answer.Body)
	}
}
