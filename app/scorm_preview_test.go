package app

import (
	"encoding/json"
	"testing"
)

// Exercise the exported runtime against a recording LMS in a fresh page for
// each attempt. A preview should restore state and finish the session without
// changing the learner's attempt, including on an answer, autosave and exit.
func TestScormPreview(t *testing.T) {
	script, err := frameFiles.ReadFile("frame/scorm.js")
	if err != nil {
		t.Fatal(err)
	}
	b := startBrowser(t)
	var tab struct{ TargetID, SessionID string }
	json.Unmarshal(b.send("Target.createTarget", map[string]any{"url": "about:blank"}), &tab)
	json.Unmarshal(b.send("Target.attachToTarget", map[string]any{"targetId": tab.TargetID, "flatten": true}), &tab)
	b.session = tab.SessionID
	b.wait(`document.readyState === 'complete'`)
	b.eval(`window.attempt = (modern, mode) => {
		const frame = document.body.appendChild(document.createElement('iframe'));
		const w = frame.contentWindow;
		let writes = 0, commits = 0, exits = 0, score = '';
		const user = {}, handlers = {};
		const modeKey = modern ? 'cmi.mode' : 'cmi.core.lesson_mode';
		const scoreKey = modern ? 'cmi.score.raw' : 'cmi.core.score.raw';
		const saved = '{"choice":0}';
		const api = {
			Initialize: () => 'true',
			GetValue: key => key === modeKey ? mode : key === 'cmi.suspend_data' ? saved : '',
			SetValue: (key, value) => { writes++; if (key === scoreKey) score = value; return 'true'; },
			Commit: () => { commits++; return 'true'; },
			[modern ? 'Terminate' : 'Finish']: () => { exits++; return 'true'; }
		};
		w.scorm2004 = modern;
		if (modern) w.API_1484_11 = api;
		else w.API = Object.fromEntries(Object.entries(api).map(([k, v]) => ['LMS' + k, v]));
		w.H5PIntegration = {contents: {'cid-1': {contentUserData: [user]}}};
		w.H5P = {instances: [{getMaxScore: () => 1, getScore: () => 1, getCurrentState: () => ({choice:1})}],
			externalDispatcher: {on: (name, fn) => { handlers[name] = fn; }}};
		const runtime = w.document.createElement('script');
		runtime.textContent = ` + quoted(string(script)) + `;
		w.document.body.appendChild(runtime);
		handlers.initialized();
		handlers.xAPI({data: {statement: {verb: {id: 'https://example.test/answered'}, object: {id: 'quiz'}}},
			getScore: () => 1, getMaxScore: () => 1});
		w.H5P.setUserData(1, 'state', {choice:1});
		w.dispatchEvent(new w.Event('pagehide'));
		frame.remove();
		return {writes, commits, exits, score, restored: user.state === saved};
	}; true`)
	for _, version := range []string{"1.2", "2004"} {
		for _, mode := range []string{"browse", "review", "normal"} {
			raw := b.eval(`attempt(` + quoted(version) + ` === '2004', ` + quoted(mode) + `)`)
			var got struct {
				Writes, Commits, Exits int
				Score                  string
				Restored               bool
			}
			if err := json.Unmarshal([]byte(raw), &got); err != nil {
				t.Fatal(err)
			}
			valid := got.Writes == 0 && got.Commits == 0
			if mode == "normal" {
				valid = got.Score == "100" && got.Commits > 0
			}
			if !valid || !got.Restored || got.Exits != 1 {
				t.Errorf("SCORM %s, %s: %s", version, mode, raw)
			}
		}
	}
}
