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

func openAudioRecorder(t *testing.T, mode string) *browser {
	t.Helper()
	// The open H5P file must close before Windows can remove the directory.
	dir := t.TempDir()
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	do(t, s, "/api/new", `{"library":"H5P.AudioRecorder 1.0","title":"Speak","language":"en"}`)
	input := filepath.Join(dir, "recorder.h5p")
	if err := s.pkg.Save(input); err != nil {
		t.Fatal(err)
	}
	if err := s.Open(input); err != nil {
		t.Fatal(err)
	}
	if err := s.ServeFrames(); err != nil {
		t.Fatal(err)
	}
	b := startBrowser(t)
	address := s.frames.base + "/play"
	if mode == "page" {
		var page bytes.Buffer
		if err := s.writePage(&page, nil, nil); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "record.html")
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
	return b
}

// Use a synthetic stream and hold the encoder's reply. Done must release
// the input even when the worker never answers. Pause must keep it usable.
func TestAudioRecorderReleasesInputOnDone(t *testing.T) {
	for _, mode := range []string{"preview", "page"} {
		t.Run(mode, func(t *testing.T) {
			b := openAudioRecorder(t, mode)
			b.eval(`
				const context = new AudioContext();
				const input = context.createMediaStreamDestination().stream;
				const track = input.getAudioTracks()[0];
				Object.defineProperty(navigator.mediaDevices, 'getUserMedia', {value: () => Promise.resolve(input)});
				const encoder = H5P.instances[0].recorder.worker;
				const send = encoder.postMessage.bind(encoder);
				let requested = false;
				encoder.postMessage = message => {
					if (message.command === 'export-wav') requested = true;
					else send(message);
				};
				true
			`)
			b.click(".button-record")
			b.wait(`!!document.querySelector('.button-pause')`)
			b.click(".button-pause")
			b.wait(`!!document.querySelector('.button-continue')`)
			if b.eval(`track.readyState`) != "live" {
				t.Fatal("Pause ended the input")
			}
			b.click(".button-continue")
			b.wait(`!!document.querySelector('.button-done')`)
			b.click(".button-done")
			b.wait(`requested && !!document.querySelector('.button-download[aria-busy="true"]')`)
			if b.eval(`track.readyState`) != "ended" {
				t.Fatal("Done left the input live while waiting for the WAV")
			}
			b.eval(`encoder.dispatchEvent(new ErrorEvent('error', {cancelable: true})); true`)
			b.wait(`!document.querySelector('.button-download') && !!document.querySelector('.h5p-theme-retry:not(:disabled)')`)
			if b.eval(`track.readyState`) != "ended" {
				t.Fatal("encoder error reopened the input")
			}
			b.eval(`context.close()`)
		})
	}
}

// Audio Recorder 1.0 adds its download button before the worker delivers
// the WAV. Reproduce both DOM transitions without requesting a microphone.
func TestAudioRecorderDownloadWaitsForItsOwnFile(t *testing.T) {
	for _, mode := range []string{"preview", "page"} {
		t.Run(mode, func(t *testing.T) {
			b := openAudioRecorder(t, mode)
			b.eval(`
				const original = document.querySelector('.h5p-audio-recorder-view');
				const take = view => {
					const button = H5P.Components.Button({
						label:'Get WAV', icon:'download', classes:'button-download',
						onClick:()=>button.dataset.pressed='yes'
					});
					const retry = H5P.Components.Button({
						label:'Start over', icon:'retry', styleType:'secondary',
						onClick:()=>retry.dataset.pressed='yes'
					});
					view.querySelector('.button-row').replaceChildren(button, retry);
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
				const retry = first.nextElementSibling, readyRetry = second.nextElementSibling;
				// Even a click before the mutation observer runs must not
				// start a new take on the worker that owes us the first.
				retry.querySelector('.h5p-theme-label').click();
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
			b.eval(`retry.click(); retry.focus(); readyRetry.click()`)
			b.press("Enter", 0)
			if b.eval(`!retry.dataset.pressed && retry.disabled && !readyRetry.disabled &&
				retry.getAttribute('aria-description')===first.textContent &&
				readyRetry.dataset.pressed==='yes' && document.activeElement===first`) != "true" {
				t.Fatal("only the pending take should prevent Retry")
			}
			b.eval(`const audio=deliver(original); true`)
			b.wait(`!first.hasAttribute('aria-busy') && first.textContent==='Get WAV' && first.getAttribute('aria-label')==='Get WAV'`)
			b.press("Enter", 0)
			b.wait(`first.dataset.pressed==='yes' && !retry.disabled && !retry.hasAttribute('aria-description')`)
			b.eval(`retry.focus()`)
			b.press("Enter", 0)
			b.wait(`retry.dataset.pressed==='yes'`)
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
			// Recording, pause and encoder errors have Retry but no Download.
			b.eval(`last.remove(); true`)
			b.wait(`again.nextElementSibling.disabled`)
			b.eval(`const recover = again.nextElementSibling; again.remove(); true`)
			b.wait(`!recover.disabled`)
			b.eval(`recover.click()`)
			b.wait(`recover.dataset.pressed==='yes'`)
		})
	}
}
