package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
)

func TestMaterial(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "Training")
	os.Mkdir(folder, 0o700)
	var picture bytes.Buffer
	png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 800, 400)))
	for name, raw := range map[string][]byte{"cat.png": picture.Bytes(), "broken.png": []byte("x"), "rules.txt": []byte("Extinguishers are checked every two years.")} {
		if err := os.WriteFile(filepath.Join(folder, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := opened(t)
	s.SettingsFile = filepath.Join(t.TempDir(), "settings.json")
	s.AskMaterial = func(bool) ([]string, error) { return []string{folder}, nil }
	call := func(path string, body, into any) int {
		raw, _ := json.Marshal(body)
		answer := request(s, "POST", path, string(raw))
		if into != nil {
			json.Unmarshal(answer.Body.Bytes(), into)
		}
		return answer.Code
	}
	var list struct {
		Collections []struct {
			ID, Name string
			Use      bool
			Count    map[string]int
		}
	}
	call("/api/material", map[string]any{"do": "add", "folder": true}, &list)
	if len(list.Collections) != 1 || list.Collections[0].Name != "Training" || list.Collections[0].Count["picture"] != 2 || !list.Collections[0].Use {
		t.Fatal(list)
	}
	id := list.Collections[0].ID

	// Nothing goes to the assistant if the user does not want it.
	call("/api/material", map[string]any{"do": "use", "id": id, "use": false}, nil)
	if u := s.readMaterial(t.Context()); u.text("rules", "") != "" {
		t.Error("material was read without permission")
	}
	call("/api/material", map[string]any{"do": "use", "id": id, "use": true}, nil)
	u := s.readMaterial(t.Context())
	text := u.text("rules", "")
	if !strings.Contains(text, "[1] rules.txt\nExtinguishers") || !strings.Contains(text, "file:cat.png") || strings.Contains(text, folder) {
		t.Error(text)
	}
	if got := u.sources(ai.Answer{Sources: []int{1, 1, 9, 0}}); len(got) != 1 || got[0].File != "rules.txt" {
		t.Error(got)
	}
	files := map[string]wished{}
	if _, err := s.commons.findWishes(t.Context(), map[string]any{"search": "file:cat.png"}, files, u.pictures); err != nil || len(files) != 1 {
		t.Error(files, err)
	}
	if _, err := s.commons.findWishes(t.Context(), map[string]any{"search": "file:../secret.png"}, files, u.pictures); err == nil {
		t.Error("a file outside the material was taken")
	}

	var found struct {
		Files []struct{ ID, Name, Preview string }
	}
	call("/api/material/files", map[string]any{"kind": "picture", "words": ""}, &found)
	if len(found.Files) != 1 || !strings.HasPrefix(found.Files[0].Preview, "data:image/jpeg") {
		t.Fatal(found)
	}
	var taken map[string]any
	if code := call("/api/material/take", map[string]any{"id": found.Files[0].ID}, &taken); code != http.StatusOK || taken["width"] != 800.0 {
		t.Error(code, taken)
	}
	if code := call("/api/material/take", map[string]any{"id": folder + "/cat.png"}, nil); code != http.StatusNotFound {
		t.Error("a path was accepted", code)
	}

	// The collections are still there after a restart, the files after removing.
	again, _ := opened(t)
	again.UseSettings(s.SettingsFile)
	if len(again.collections()) != 1 {
		t.Error("the collection is gone")
	}
	call("/api/material", map[string]any{"do": "remove", "id": id}, &list)
	if _, err := os.Stat(folder + "/cat.png"); err != nil || len(s.collections()) != 0 {
		t.Error(err, s.collections())
	}
}
