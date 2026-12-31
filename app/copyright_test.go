package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"
)

// A page of the test beside the H5P editor. It looks what the editor shows,
// takes the content back, chooses another version for one picture and takes it
// back again.
const editorProbe = `<!doctype html><iframe id="h5p" src="edit" style="width:900px;height:900px"></iframe><script>
const frame = document.getElementById('h5p');
const pause = () => new Promise((done) => setTimeout(done, 200));
const collect = (id) => new Promise((done) => {
  addEventListener('message', function answer(event) {
    if (event.data.id !== id) return;
    removeEventListener('message', answer);
    done(event.data);
  });
  frame.contentWindow.postMessage({ type: 'collect', id }, '*');
});
(async () => {
  let form;
  for (let tries = 0; tries < 150; tries++) {
    await pause();
    form = frame.contentDocument?.querySelector('iframe')?.contentDocument;
    if (form?.querySelector('.field-name-behaviour')) break;
  }
  await pause();
  const all = (name) => [...form.querySelectorAll('.field-name-image .h5p-editor-dialog .field-name-' + name + ' select')];
  const result = {
    complete: !!form?.querySelector('.field-name-behaviour'),
    licenses: all('license').map((one) => one.value), versions: all('version').map((one) => one.value),
  };
  result.opened = (await collect(1)).content?.params.params;
  const version = all('version')[1];
  if (version) {
    version.value = 'CC0 1.0';
    version.dispatchEvent(new Event('change', { bubbles: true }));
  }
  result.changed = (await collect(2)).content?.params.params;
  fetch('probe', { method: 'POST', body: JSON.stringify(result) });
})();
</script>`

// Pictures were stored with licenses that the form for copyright only knows as
// versions of "PD". Such files must open in the H5P editor and keep them.
func TestEditorWithPublicDomainPictures(t *testing.T) {
	var browser string
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome"} {
		if found, err := exec.LookPath(name); err == nil {
			browser = found
			break
		}
	}
	if browser == "" {
		t.Skip("needs Chromium or Chrome")
	}
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.ServeFrames(); err != nil {
		t.Fatal(err)
	}
	request(s, "POST", "/api/new", `{"library":"H5P.MemoryGame 1.3","title":"T","language":"en"}`)
	var picture bytes.Buffer
	png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 8, 8)))
	if err := s.pkg.AddMedia("images/a.png", picture.Bytes()); err != nil {
		t.Fatal(err)
	}
	copyrights := []string{`{"license":"CC0 1.0","title":"A"}`, `{"license":"CC PDM","title":"B"}`, `{"license":"PD","version":"CC0 1.0","title":"C"}`}
	var cards []any
	for _, copyright := range copyrights {
		cards = append(cards, map[string]any{"image": map[string]any{"path": "images/a.png", "mime": "image/png", "width": 8, "height": 8, "copyright": json.RawMessage(copyright)}, "imageAlt": "A"})
	}
	content, err := json.Marshal(map[string]any{"cards": cards})
	if err == nil {
		err = s.pkg.SetContent(content)
	}
	if err != nil {
		t.Fatal(err)
	}

	results := make(chan []byte, 1)
	s.frames.mux.HandleFunc("GET /probe.html", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, editorProbe) })
	s.frames.mux.HandleFunc("POST /probe", func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		results <- data
	})
	profile, err := os.MkdirTemp("", "chromium")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(profile) // the browser may still write while it ends
	command := exec.Command(browser, "--headless=new", "--no-sandbox", "--disable-gpu", "--no-first-run", "--user-data-dir="+profile, s.frames.base+"/probe.html")
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	defer command.Wait()
	defer command.Process.Kill()

	var result struct {
		Complete           bool
		Licenses, Versions []string
		Opened, Changed    struct {
			Cards []struct {
				Image struct{ Copyright map[string]string }
			}
		}
	}
	select {
	case data := <-results:
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err, string(data))
		}
	case <-time.After(time.Minute):
		t.Fatal("the browser did not answer")
	}
	if !result.Complete {
		t.Error("fields are missing in the H5P editor")
	}
	if got, _ := json.Marshal([]any{result.Licenses, result.Versions}); string(got) != `[["PD","PD","PD"],["CC0 1.0","CC PDM","CC0 1.0"]]` {
		t.Errorf("the editor shows %s", got)
	}
	if len(result.Opened.Cards) != 3 || len(result.Changed.Cards) != 3 {
		t.Fatalf("no content from the editor: %+v", result)
	}
	for i, want := range copyrights {
		if got, _ := json.Marshal(result.Opened.Cards[i].Image.Copyright); !sameJSON(t, got, want) {
			t.Errorf("opening changed %s into %s", want, got)
		}
		if i == 1 {
			want = `{"license":"PD","version":"CC0 1.0","title":"B"}`
		}
		if got, _ := json.Marshal(result.Changed.Cards[i].Image.Copyright); !sameJSON(t, got, want) {
			t.Errorf("after choosing: %s, want %s", got, want)
		}
	}
}

func sameJSON(t *testing.T, a []byte, b string) bool {
	var x, y map[string]string
	if err := json.Unmarshal([]byte(b), &y); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(a, &x)
	return maps.Equal(x, y)
}
