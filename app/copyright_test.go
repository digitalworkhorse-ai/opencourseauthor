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
	"path/filepath"
	"sync"
	"sync/atomic"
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
const send = (result) => fetch('probe', { method: 'POST', body: JSON.stringify(result) });
const problems = [];
const watch = (target) => target.addEventListener('error', (event) => problems.push(event.message || 'not loaded: ' + (event.target.src || event.target.href)), true);
let step = 'opening the editor';
const collect = (id) => new Promise((done, failed) => {
  setTimeout(() => failed(new Error('no answer')), 10000);
  addEventListener('message', function answer(event) {
    if (event.data.id !== id) return;
    removeEventListener('message', answer);
    done(event.data);
  });
  frame.contentWindow.postMessage({ type: 'collect', id }, '*');
});
(async () => {
  let form;
  let watched;
  for (let tries = 0; tries < 150; tries++) {
    await pause();
    if (watched !== frame.contentWindow && frame.contentDocument?.URL !== 'about:blank') watch(watched = frame.contentWindow);
    form = frame.contentDocument?.querySelector('iframe')?.contentDocument;
    if (form?.querySelector('.field-name-behaviour')) break;
  }
  if (!form?.querySelector('.field-name-behaviour')) {
    throw new Error('not complete after 30 seconds: ' + frame.contentDocument?.readyState + ', ' + (form ? form.body?.innerText.slice(0, 300) : 'no form'));
  }
  await pause();
  const all = (name) => [...form.querySelectorAll('.field-name-image .h5p-editor-dialog .field-name-' + name + ' select')];
  const result = {
    complete: !!form?.querySelector('.field-name-behaviour'),
    licenses: all('license').map((one) => one.value), versions: all('version').map((one) => one.value),
  };
  step = 'taking the content';
  result.opened = (await collect(1)).content?.params.params;
  const version = all('version')[1];
  if (version) {
    version.value = 'CC0 1.0';
    version.dispatchEvent(new Event('change', { bubbles: true }));
  }
  step = 'taking the content after choosing';
  result.changed = (await collect(2)).content?.params.params;
  await send(result);
})().catch((error) => send({ error: step + ': ' + error.message, problems }));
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
	var opened atomic.Bool
	asked := opened.Load
	s.frames.mux.HandleFunc("GET /probe.html", func(w http.ResponseWriter, r *http.Request) {
		opened.Store(true)
		io.WriteString(w, editorProbe)
	})
	s.frames.mux.HandleFunc("POST /probe", func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		results <- data
	})
	// On a new machine the browser sometimes loses its network at the first
	// start and never asks for the page. Only then it may start again.
	var said string
	for try := 1; !asked(); try++ {
		if try > 3 {
			t.Fatalf("the browser never asked for the page, it said:\n%s", said)
		}
		said = startProbe(t, browser, s.frames.base+"/probe.html", asked)
	}

	var result struct {
		Error              string
		Problems           []string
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
		t.Fatal("the page did not answer")
	}
	if result.Error != "" {
		t.Fatalf("%s\nproblems in the page: %q", result.Error, result.Problems)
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

// startProbe opens the address in a browser that runs until the end of the
// test. If the browser does not ask for the page, it is stopped after 25
// seconds, and startProbe returns what it said.
func startProbe(t *testing.T, browser, address string, asked func() bool) string {
	t.Helper()
	profile, err := os.MkdirTemp("", "chromium")
	if err != nil {
		t.Fatal(err)
	}
	log, err := os.Create(filepath.Join(t.TempDir(), "browser.log"))
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(browser, "--headless=new", "--no-sandbox", "--disable-gpu", "--no-first-run", "--user-data-dir="+profile, address)
	command.Stdout, command.Stderr = log, log
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	stop := sync.OnceFunc(func() {
		command.Process.Kill()
		command.Wait()
		log.Close()
		os.RemoveAll(profile) // the browser may still write while it ends
	})
	t.Cleanup(stop)
	for end := time.Now().Add(25 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if asked() {
			return ""
		}
	}
	stop()
	text, _ := os.ReadFile(log.Name())
	return string(text[max(0, len(text)-4000):])
}
