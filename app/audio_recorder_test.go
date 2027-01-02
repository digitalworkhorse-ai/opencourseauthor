package app

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"
)

// Audio Recorder 1.0 adds its download button before the worker delivers
// the WAV. Reproduce both DOM transitions without requesting a microphone.
func TestAudioRecorderDownloadWaitsForItsOwnFile(t *testing.T) {
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	do(t, s, "/api/new", `{"library":"H5P.AudioRecorder 1.0","title":"Speak","language":"en"}`)
	input := filepath.Join(t.TempDir(), "recorder.h5p")
	if err := s.pkg.Save(input); err != nil {
		t.Fatal(err)
	}
	if err := s.Open(input); err != nil {
		t.Fatal(err)
	}
	if err := s.ServeFrames(); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"preview", "page"} {
		t.Run(mode, func(t *testing.T) {
			b := startBrowser(t)
			address := s.frames.base + "/play"
			if mode == "page" {
				var page bytes.Buffer
				if err := s.writePage(&page, nil, nil); err != nil {
					t.Fatal(err)
				}
				file := filepath.Join(t.TempDir(), "record.html")
				if err := os.WriteFile(file, page.Bytes(), 0600); err != nil {
					t.Fatal(err)
				}
				address = (&url.URL{Scheme: "file", Path: filepath.ToSlash(file)}).String()
			}
			var target struct{ TargetID, SessionID string }
			json.Unmarshal(b.send("Target.createTarget", map[string]any{"url": address}), &target)
			json.Unmarshal(b.send("Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}), &target)
			b.session = target.SessionID

			b.wait(`!!document.querySelector('.h5p-audio-recorder-view .button-record')`)
			b.eval(`
				const original = document.querySelector('.h5p-audio-recorder-view');
				const take = view => {
					const button = H5P.Components.Button({
						label:'Get WAV', icon:'download', classes:'button-download',
						onClick:()=>button.dataset.pressed='yes'
					});
					view.querySelector('.button-row').replaceChildren(button);
					return button;
				};
				const deliver = view => {
					const player = document.createElement('div'), audio = document.createElement('audio');
					player.className = 'h5p-audio-recorder-player';
					const source = document.createElement('source');
					audio.append(source);
					player.append(audio);
					view.append(player);
					source.src = URL.createObjectURL(new Blob([], {type:'audio/wav'}));
					return player;
				};
				const other = original.cloneNode(true);
				document.body.append(other);
				const first = take(original), second = take(other);
				first.focus();
				deliver(other);
				true`)
			b.eval(`first.click(); second.click()`)
			if b.eval(`!first.dataset.pressed && second.dataset.pressed==='yes' &&
				first.getAttribute('aria-disabled')==='true' && first.getAttribute('aria-busy')==='true' &&
				document.activeElement===first && first.textContent && first.textContent!=='Get WAV' &&
				first.getAttribute('aria-label')===first.textContent`) != "true" {
				t.Fatal("only the unready recorder should block a download and announce progress")
			}
			b.press("Enter", 0)
			if b.eval(`!first.dataset.pressed`) != "true" {
				t.Fatal("an early keyboard download reached the recorder")
			}
			b.eval(`const audio=deliver(original); true`)
			b.wait(`!first.hasAttribute('aria-busy') && first.textContent==='Get WAV' && first.getAttribute('aria-label')==='Get WAV'`)
			b.press("Enter", 0)
			b.wait(`first.dataset.pressed==='yes'`)
			b.eval(`audio.remove(); const again=take(original); true`)
			b.eval(`again.click()`)
			if b.eval(`!again.dataset.pressed && again.getAttribute('aria-disabled')==='true'`) != "true" {
				t.Fatal("second take reused an earlier WAV")
			}
			b.eval(`const last = deliver(original); last.querySelector('source').removeAttribute('src'); again.click()`)
			if b.eval(`!again.dataset.pressed`) != "true" {
				t.Fatal("empty player source allowed a download")
			}
			b.eval(`last.querySelector('source').src = URL.createObjectURL(new Blob([], {type:'audio/wav'})); true`)
			b.eval(`again.click()`)
			b.wait(`again.dataset.pressed==='yes'`)
		})
	}
}
