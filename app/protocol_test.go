package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProtocol(t *testing.T) {
	s, _ := opened(t)
	s.UseSettings(filepath.Join(t.TempDir(), "settings.json"))
	all := func() string {
		files, _ := filepath.Glob(filepath.Join(s.ProtocolFolder(), "*"))
		text := ""
		for _, file := range files {
			raw, _ := os.ReadFile(file)
			text += string(raw)
		}
		return text
	}
	request(s, "POST", "/api/edits", `[{"path":["intro"],"value":"Before"}]`)
	if all() != "" {
		t.Error("written although it is off")
	}
	if w := request(s, "POST", "/api/protocol", `{"on":true}`); !strings.Contains(w.Body.String(), "true") {
		t.Fatal(w.Body)
	}
	request(s, "POST", "/api/edits", `[{"path":["intro"],"value":"Typed"}]`)
	request(s, "POST", "/api/ai/connect", `{"provider":"claude","key":"secret-key"}`)
	request(s, "POST", "/api/log", `{"click":"Save","view":"start"}`)
	request(s, "POST", "/api/nothing", `{}`)
	text := all()
	if !strings.Contains(text, "Typed") || !strings.Contains(text, `"click":"Save"`) || !strings.Contains(text, `"status":4`) {
		t.Error(text)
	}
	if strings.Contains(text, "secret-key") {
		t.Error("the key is in the protocol")
	}
	if !strings.Contains(string(s.pkg.Content()), "Typed") {
		t.Error("the request did not get its body")
	}
	request(s, "POST", "/api/protocol", `{"on":false}`)
	request(s, "POST", "/api/edits", `[{"path":["intro"],"value":"After"}]`)
	if strings.Contains(all(), "After") {
		t.Error("written after it was turned off")
	}
}
