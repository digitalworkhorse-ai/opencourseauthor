package app

// The formatted text field (ui/richtext.js) is tried in a real browser: a
// headless Chromium, steered over its DevTools pipe. Without one the tests are
// skipped. CHROMIUM names another program.

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"
)

type browser struct {
	t       *testing.T
	in      io.Writer
	answers chan []byte
	session string
	id      int
}

func (b *browser) send(method string, params map[string]any) json.RawMessage {
	b.t.Helper()
	result, failed := b.call(method, params)
	if failed != nil {
		b.t.Fatalf("%s: %s", method, failed)
	}
	return result
}

// call is send that returns the error the browser answers with.
func (b *browser) call(method string, params map[string]any) (result, failed json.RawMessage) {
	b.t.Helper()
	b.id++
	message := map[string]any{"id": b.id, "method": method, "params": params}
	if b.session != "" {
		message["sessionId"] = b.session
	}
	raw, _ := json.Marshal(message)
	if _, err := b.in.Write(append(raw, 0)); err != nil {
		b.t.Fatal(err)
	}
	deadline := time.After(30 * time.Second)
	for {
		select {
		case raw, ok := <-b.answers:
			if !ok {
				b.t.Fatal("the browser is gone")
			}
			var answer struct {
				ID            int
				Result, Error json.RawMessage
			}
			json.Unmarshal(raw, &answer)
			if answer.ID != b.id {
				continue
			}
			return answer.Result, answer.Error
		case <-deadline:
			b.t.Fatal(method, ": no answer")
		}
	}
}

// eval runs a script on the page and returns its value as text.
func (b *browser) eval(script string) string {
	b.t.Helper()
	return b.value(script, b.send("Runtime.evaluate", evaluation(script)))
}

func evaluation(script string) map[string]any {
	return map[string]any{"expression": script, "awaitPromise": true, "returnByValue": true}
}

// value is what Runtime.evaluate answered, as text.
func (b *browser) value(script string, answer json.RawMessage) string {
	b.t.Helper()
	var result struct {
		Result           struct{ Value any }
		ExceptionDetails json.RawMessage
	}
	json.Unmarshal(answer, &result)
	if result.ExceptionDetails != nil {
		b.t.Fatalf("%s: %s", script, result.ExceptionDetails)
	}
	if text, ok := result.Result.Value.(string); ok {
		return text
	}
	raw, _ := json.Marshal(result.Result.Value)
	return string(raw)
}

// wait runs the script until it is true. It may run while the page is loaded
// again; an answer that got lost that way is asked for once more.
func (b *browser) wait(script string) {
	b.t.Helper()
	for range 200 {
		answer, failed := b.call("Runtime.evaluate", evaluation(script))
		if failed != nil && !navigated(failed) {
			b.t.Fatalf("Runtime.evaluate: %s", failed)
		}
		if failed == nil && b.value(script, answer) == "true" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	b.t.Fatal("never true: ", script)
}

func navigated(failed json.RawMessage) bool {
	var e struct{ Message string }
	return json.Unmarshal(failed, &e) == nil && e.Message == "Inspected target navigated or closed"
}

var keyCodes = map[string]int{"Enter": 13, "Backspace": 8, "Delete": 46, "Tab": 9, "ArrowLeft": 37, "ArrowUp": 38, "ArrowRight": 39, "ArrowDown": 40, "Home": 36, "End": 35, "Escape": 27}

// press presses one key. modifiers: 1 Alt, 2 Control, 8 Shift.
func (b *browser) press(key string, modifiers int) {
	b.t.Helper()
	code := keyCodes[key]
	if code == 0 {
		code = int(strings.ToUpper(key)[0])
	}
	// Chrome on macOS expects Command for editing shortcuts and explicit
	// movement commands for the virtual Home and End keys.
	var edit string
	if runtime.GOOS == "darwin" {
		// Embedded H5P content forwards Control-comma to the host. The
		// Mac window handles Command-comma separately in the app menu.
		child := key == "," && b.eval(`document.activeElement?.tagName === "IFRAME"`) == "true"
		if modifiers&3 == control && !child {
			modifiers = modifiers&^control | 4 // Keep Shift and leave AltGr intact.
			edit = map[string]string{"a": "selectAll", "End": "moveToEndOfDocument", "Home": "moveToBeginningOfDocument"}[key]
		} else if modifiers == 0 {
			edit = map[string]string{"End": "moveToEndOfLine", "Home": "moveToBeginningOfLine"}[key]
		}
	}
	down := map[string]any{"type": "rawKeyDown", "key": key, "windowsVirtualKeyCode": code, "modifiers": modifiers}
	if edit != "" {
		down["commands"] = []string{edit}
	}
	if key == "Enter" {
		down["type"], down["text"] = "keyDown", "\r"
	}
	b.send("Input.dispatchKeyEvent", down)
	b.send("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": key, "windowsVirtualKeyCode": code, "modifiers": modifiers})
}

// write types like a keyboard does, "\n" is the Enter key.
func (b *browser) write(text string) {
	b.t.Helper()
	for _, r := range text {
		if r == '\n' {
			b.press("Enter", 0)
			continue
		}
		b.send("Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": string(r), "text": string(r)})
		b.send("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": string(r)})
	}
}

func (b *browser) click(selector string) {
	b.t.Helper()
	var at []float64
	json.Unmarshal([]byte(b.eval(`(() => { const n = document.querySelector(`+quoted(selector)+`); n.scrollIntoView({ block: 'nearest', inline: 'nearest' }); const r = n.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2]; })()`)), &at)
	for _, kind := range []string{"mousePressed", "mouseReleased"} {
		b.send("Input.dispatchMouseEvent", map[string]any{"type": kind, "x": at[0], "y": at[1], "button": "left", "clickCount": 1})
	}
}

func quoted(text string) string {
	raw, _ := json.Marshal(text)
	return string(raw)
}

func startBrowser(t *testing.T) *browser {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the pipe to the browser needs Unix")
	}
	program := os.Getenv("CHROMIUM")
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome"} {
		if program == "" {
			program, _ = exec.LookPath(name)
		}
	}
	if program == "" {
		t.Skip("no Chromium found")
	}
	commands, in, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	out, answers, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	profile, err := os.MkdirTemp("", "chromium")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--headless", "--remote-debugging-pipe", "--user-data-dir=" + profile, "--no-first-run", "--disable-gpu", "--window-size=1200,900", "--lang=en", "--accept-lang=en-US,en",
		"--no-sandbox"} // it only loads our own page, and containers often have none
	command := exec.Command(program, args...)
	command.ExtraFiles = []*os.File{commands, answers} // 3 and 4
	if err := command.Start(); err != nil {
		t.Skip("Chromium does not start: ", err)
	}
	commands.Close()
	answers.Close()
	b := &browser{t: t, in: in, answers: make(chan []byte, 1000)}
	go func() {
		defer close(b.answers)
		reader := bufio.NewReader(out)
		for {
			raw, err := reader.ReadBytes(0)
			if err != nil {
				return
			}
			if raw = raw[:len(raw)-1]; strings.HasPrefix(string(raw), `{"id"`) {
				b.answers <- raw
			}
		}
	}()
	t.Cleanup(func() {
		b.session = ""
		b.id++
		raw, _ := json.Marshal(map[string]any{"id": b.id, "method": "Browser.close"})
		in.Write(append(raw, 0))
		done := make(chan error)
		go func() { done <- command.Wait() }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			command.Process.Kill()
			<-done
		}
		in.Close()
		out.Close()
		for range 20 { // helpers of the browser may still write
			if os.RemoveAll(profile) == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	return b
}

type page struct {
	*browser
	s     *Server
	path  string
	mu    sync.Mutex
	edits []string
}

const richJS = `document.querySelector('.sheet .rich')`

// openPage shows a learning page with one text in the browser.
func openPage(t *testing.T, html string) *page {
	t.Helper()
	return openExercise(t, "H5P.Column", map[string]any{"content": []any{onColumn(textPart("H5P.AdvancedText", html))}})
}

// textPart is a text as a part of another exercise. openExercise fills in the
// version of the library.
func textPart(library, html string) map[string]any {
	return map[string]any{"library": library, "params": map[string]any{"text": html}, "metadata": map[string]any{"contentType": "Text", "title": "T", "license": "U"},
		"subContentId": "11111111-1111-4111-8111-111111111111"}
}

func onColumn(part map[string]any) map[string]any {
	return map[string]any{"useSeparator": "auto", "content": part}
}

// openExercise shows a new exercise of one type, with the given values in its
// content, in the browser.
func openExercise(t *testing.T, machine string, values map[string]any) *page {
	t.Helper()
	b := startBrowser(t)
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	var main *h5p.Library
	versions := map[string]string{}
	for name, lib := range s.types {
		versions[lib.MachineName] = name
		if lib.MachineName == machine {
			main = lib
		}
	}
	pkg, err := h5p.Create("Page", "en", main, s.types)
	if err != nil {
		t.Fatal(err)
	}
	for key, one := range values {
		value, _ := json.Marshal(one)
		for library, version := range versions {
			value = []byte(strings.ReplaceAll(string(value), `"library":`+quoted(library), `"library":`+quoted(version)))
		}
		var path []any
		for _, step := range strings.Split(key, "/") {
			path = append(path, step)
		}
		if err := pkg.Apply(h5p.Edit{Path: path, Value: value}); err != nil {
			t.Fatal(key, ": ", err)
		}
	}
	if err := pkg.AddLibraries(s.types); err != nil {
		t.Fatal(err)
	}
	p := &page{browser: b, s: s, path: filepath.Join(t.TempDir(), "page.h5p")}
	if err := pkg.Save(p.path); err != nil {
		t.Fatal(err)
	}
	pkg.Close()
	if err := s.Open(p.path); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/edits" {
			body, _ := io.ReadAll(r.Body)
			p.mu.Lock()
			p.edits = append(p.edits, string(body))
			p.mu.Unlock()
			r.Body = io.NopCloser(strings.NewReader(string(body)))
		}
		s.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		server.Close()
		s.pkg.Close()
	})
	var target struct{ TargetID, SessionID string }
	json.Unmarshal(b.send("Target.createTarget", map[string]any{"url": server.URL}), &target)
	json.Unmarshal(b.send("Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}), &target)
	b.session = target.SessionID
	// The first script may run while the page is still coming.
	b.wait(`document.readyState === 'complete' && typeof state === 'object'`)
	b.wait(`!!document.querySelector('.sheet :is(.rich, .point, textarea, input)')`)
	return p
}

// stored leaves the field and returns the text in the exercise.
func (p *page) stored() string {
	p.t.Helper()
	p.eval(`document.activeElement.blur(); queue.then(() => 1)`)
	p.s.mu.RLock()
	defer p.s.mu.RUnlock()
	var content struct {
		Content []struct {
			Content struct{ Params struct{ Text string } }
		}
	}
	if err := json.Unmarshal(p.s.pkg.Content(), &content); err != nil {
		p.t.Fatal(err)
	}
	return content.Content[0].Content.Params.Text
}

// empty removes the text of the field and leaves the cursor in it.
func (p *page) empty() {
	p.t.Helper()
	p.click(".sheet .rich")
	p.press("a", 2)
	p.press("Backspace", 0)
}

func (p *page) paste(html, text string) {
	p.t.Helper()
	p.eval(`(() => { const data = new DataTransfer(); if (` + quoted(html) + `) data.setData('text/html', ` + quoted(html) + `); data.setData('text/plain', ` + quoted(text) + `);
		document.activeElement.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true })); })()`)
}

func (p *page) expect(want string) {
	p.t.Helper()
	if got := p.stored(); got != want {
		p.t.Errorf("stored:\n%q\nwant:\n%q", got, want)
	}
}

// Written like by another program: any saving would change these bytes.
const foreignText = `<h2>Title</h2><p>A <strong>bold</strong> word and \(a**b**c\), x ** y.</p>` +
	`<p> spaced&nbsp;&nbsp;out </p><p>### no heading</p><ul><li>one</li><li></li></ul><ol><li>first</li></ol><p>&nbsp;</p><p>&nbsp;</p>`

func TestTextThatWasNotChangedStays(t *testing.T) {
	p := openPage(t, foreignText)
	before := p.s.pkg.Content()

	if got := p.eval(richJS + `.querySelector('h2, strong') && ` + richJS + `.innerText.includes('**bold')`); got != "false" {
		t.Error("the field does not show the formatting:", got, p.eval(richJS+`.innerHTML`))
	}
	p.click(".sheet .rich p")
	for _, key := range []string{"ArrowRight", "ArrowDown", "End", "Home", "ArrowUp"} {
		p.press(key, 0)
	}
	p.press("a", 2)
	p.press("b", 2) // bold and back again
	p.press("z", 2)
	p.click("#file")
	p.click(".sheet .rich")
	p.press("s", 2)
	p.click(".sheet .rich")
	p.click("#design")
	p.wait(`mode === 'design'`)
	p.click("#simple")
	p.wait(`mode === 'simple' && !!` + richJS)
	p.click(".sheet .rich")
	p.eval(`goHome().then(() => 1)`)
	p.eval(`(choosing = false, render(), 1)`)
	p.click(".sheet .rich")
	p.eval(`save(); queue.then(() => 1)`)

	p.stored()
	if len(p.edits) != 0 {
		t.Error("edits were sent:", p.edits)
	}
	if after := p.s.pkg.Content(); string(after) != string(before) {
		t.Errorf("content changed:\n%s\n%s", before, after)
	}
	if saved := entry(t, p.path, "content/content.json"); saved != string(before) {
		t.Error("saved content changed:", saved)
	}

	// A change keeps what was not touched.
	p.click(".sheet .rich h2")
	p.press("End", 0)
	p.write("!")
	p.expect("<h2>Title!</h2>\n<p>A <strong>bold</strong> word and \\(a**b**c\\), x ** y.</p>\n<p>spaced&nbsp;&nbsp;out</p>\n<p>### no heading</p>\n" +
		"<ul><li>one</li><li></li></ul>\n<ol><li>first</li></ol>\n")
}

func TestTypingMarkdown(t *testing.T) {
	p := openPage(t, "<p>x</p>")
	p.empty()
	p.write("# Title\n## Part\n- one\ntwo\n\n1. first\nsecond\n\nthen\n3. Oktober\na **bold**  word\n\nend ")
	if got := p.eval(richJS + `.innerText.includes('\u00a0') || /[#]|\*\*|^- /m.test(` + richJS + `.innerText)`); got != "false" {
		t.Error("markers or non-breaking spaces:", p.eval(richJS+`.innerHTML`))
	}
	p.expect("<h2>Title</h2>\n<h3>Part</h3>\n<ul><li>one</li><li>two</li></ul>\n<ol><li>first</li><li>second</li></ol>\n" +
		"<p>then</p>\n<p>3. Oktober</p>\n<p>a <strong>bold</strong>  word</p>\n<p>&nbsp;</p>\n<p>end</p>\n")

	// Undo brings the characters back, then removes them. Redo goes forward.
	p.empty()
	p.write("- ")
	if got := p.eval(richJS + `.innerHTML`); got != "<ul><li><br></li></ul>" {
		t.Error("no list:", got)
	}
	p.press("z", 2)
	if got := p.eval(richJS + `.textContent`); got != "- " {
		t.Errorf("undo of the list: %q", got)
	}
	p.press("z", 10)
	p.write("item")
	p.expect("<ul><li>item</li></ul>\n")

	// Enter and Backspace in headings and lists.
	p.empty()
	p.write("# AB")
	p.press("ArrowLeft", 0)
	p.press("Enter", 8) // Shift+Enter is a new line like Enter
	p.press("Backspace", 0)
	p.press("Backspace", 0) // joins the two
	p.press("End", 0)
	p.write("\ntext\n- a\nb")
	p.press("Home", 0)
	p.press("Backspace", 0) // no item any more
	p.press("Backspace", 0) // goes to the line above
	p.expect("<h2>AB</h2>\n<p>text</p>\n<ul><li>ab</li></ul>\n")

	// A heading has no bold words, and bold words have no stars.
	p.empty()
	p.write("# a **b** c")
	p.press("a", 2)
	p.press("b", 2)
	p.expect("<h2>a **b** c</h2>\n")
	p.empty()
	p.write("2*3")
	p.press("a", 2)
	p.press("b", 2)
	p.expect("<p><strong>2</strong>*<strong>3</strong></p>\n")

	// Ctrl+B for what is typed next.
	p.empty()
	p.write("a ")
	p.press("b", 2)
	p.write("fat one")
	p.press("b", 2)
	p.write(" z")
	p.expect("<p>a <strong>fat one</strong> z</p>\n")

	// On a Ukrainian keyboard the B key writes another letter.
	p.empty()
	p.write("word")
	p.press("a", 2)
	p.send("Input.dispatchKeyEvent", map[string]any{"type": "rawKeyDown", "key": "и", "code": "KeyB", "modifiers": 2})
	p.expect("<p><strong>word</strong></p>\n")

	// The buttons, with the mouse and with the keyboard.
	p.empty()
	p.write("list")
	p.click(".sheet .formatbar [data-format=ol]")
	p.expect("<ol><li>list</li></ol>\n")
	p.click(".sheet .rich")
	p.press("Tab", 8)
	if got := p.eval(`document.activeElement.getAttribute('aria-label')`); got != "Heading" {
		t.Error("Shift+Tab goes to", got)
	}
	p.press("Enter", 0)
	p.expect("<h2>list</h2>\n")
}

func TestPasting(t *testing.T) {
	p := openPage(t, "<p>x</p>")
	p.empty()
	p.paste("", "# One\r\n\r\n* point\r\n2. Mai\r\n1. a\r\n2. b\r\n**fat** and \\(x**2**\\)\r\n### Three")
	p.expect("<h2>One</h2>\n<p>&nbsp;</p>\n<ul><li>point</li></ul>\n<p>2. Mai</p>\n<ol><li>a</li><li>b</li></ol>\n" +
		"<p><strong>fat</strong> and \\(x**2**\\)</p>\n<h3>Three</h3>\n")

	p.empty()
	p.paste(`<html><head><style>p{}</style></head><body>
<h1 class="x" style="color:red">Big <b>title</b></h1>
<h4>Small</h4>
<p class="MsoListParagraph" style="mso-list:l0 level1 lfo1"><!--[if !supportLists]--><span style="mso-list:Ignore">·<span>&nbsp;&nbsp; </span></span><!--[endif]-->dot</p>
<p class="MsoListParagraph" style="mso-list:l1 level1 lfo2"><span style="mso-list:Ignore">1.<span>&nbsp; </span></span>number
  one</p>
<p><b>b</b> <span style="font-weight:700">w</span> <span style="font-weight: bold">v</span> <b style="font-weight:normal">plain</b> <i>i</i> <a href="javascript:alert(1)">link</a><img src="x" onerror="window.bad=1"><script>window.bad=2</script></p>
<table><tr><td>c1</td><td><p>c2</p></td></tr><tr><td>d</td></tr></table>
<div>line<br>next&nbsp;word</div><iframe src="y"></iframe><ul><li><p>in item</p><ul><li>deeper</li></ul></li></ul></body></html>`, "ignored")
	p.expect("<h2>Big title</h2>\n<h3>Small</h3>\n<ul><li>dot</li></ul>\n<ol><li>number one</li></ol>\n" +
		"<p><strong>b</strong> <strong>w</strong> <strong>v</strong> plain i link</p>\n<p>c1 c2</p>\n<p>d</p>\n<p>line</p>\n<p>next word</p>\n" +
		"<ul><li>in item</li><li>deeper</li></ul>\n")
	if got := p.eval(`String(window.bad)`); got != "undefined" {
		t.Error("foreign script ran")
	}
	if got := p.eval(`document.querySelectorAll('.rich :not(p, h2, h3, ul, ol, li, strong, br), .rich [style], .rich [class]').length`); got != "0" {
		t.Error("foreign HTML in the field:", p.eval(richJS+`.innerHTML`))
	}

	// Numbered lines and empty lines of a web page.
	p.empty()
	p.paste("<div>1. a</div><div>2. b</div><div><br></div><div>c<br><br>d</div>", "")
	p.expect("<ol><li>a</li><li>b</li></ol>\n<p>&nbsp;</p>\n<p>c</p>\n<p>&nbsp;</p>\n<p>d</p>\n")

	// Into a line: words stay in it, lines split it.
	p.empty()
	p.write("ab")
	p.press("ArrowLeft", 0)
	p.paste("<meta charset=utf-8><h2><span>X</span></h2>", "X")
	p.expect("<p>aXb</p>\n")
	p.click(".sheet .rich")
	p.press("End", 0)
	p.press("ArrowLeft", 0)
	p.paste("<p>1</p><ul><li>2</li></ul>", "")
	p.expect("<p>aX1</p>\n<ul><li>2b</li></ul>\n")

	// Real copy and paste within the field keeps the formats.
	p.empty()
	p.write("# H\n- **i**")
	p.press("a", 2)
	p.send("Input.dispatchKeyEvent", map[string]any{"type": "rawKeyDown", "key": "c", "windowsVirtualKeyCode": 67, "modifiers": 2, "commands": []string{"copy"}})
	p.press("End", 2)
	p.press("ArrowRight", 0)
	p.press("Enter", 0)
	p.send("Input.dispatchKeyEvent", map[string]any{"type": "rawKeyDown", "key": "v", "windowsVirtualKeyCode": 86, "modifiers": 2, "commands": []string{"paste"}})
	p.expect("<h2>H</h2>\n<ul><li><strong>i</strong></li></ul>\n<h2>H</h2>\n<ul><li><strong>i</strong></li></ul>\n")
}

func TestFormulasStay(t *testing.T) {
	p := openPage(t, `<p>Area \(a*b**c_d\) done</p>`)
	p.click(".sheet .rich")
	p.press("a", 2)
	p.press("b", 2)
	p.expect("<p><strong>Area \\(a*b**c_d\\) done</strong></p>\n")

	p.empty()
	p.write("\\(x **y** z\\) and \\(**q**\\)")
	p.expect("<p>\\(x **y** z\\) and \\(**q**\\)</p>\n")

	// The formula button writes at the cursor.
	p.empty()
	p.write("ab")
	p.press("ArrowLeft", 0)
	p.click("#formula")
	p.wait(`!!document.querySelector('dialog.formula textarea')`)
	p.write("x*y")
	p.click("dialog.formula .primary")
	p.write("!")
	p.expect("<p>a\\(x*y\\)!b</p>\n")

	// and changes the one the cursor is in.
	p.click(".sheet .rich")
	p.press("End", 0)
	for range 4 {
		p.press("ArrowLeft", 0)
	}
	p.click("#formula")
	p.wait(`document.querySelector('dialog.formula textarea')?.value === 'x*y'`)
	p.press("a", 2)
	p.write("z")
	p.click("dialog.formula .primary")
	p.expect("<p>a\\(z\\)!b</p>\n")
}

// As with a textarea, what was typed is there after Ctrl+S or another view.
func TestChangeIsSaved(t *testing.T) {
	p := openPage(t, "<p>x</p>")
	p.empty()
	p.write("- saved")
	p.press("s", 2)
	p.wait(`queue.then(() => !state.dirty)`)
	if got := entry(t, p.path, "content/content.json"); !strings.Contains(got, "saved") {
		t.Error("Ctrl+S did not save:", got)
	}
	p.click(".sheet .rich")
	p.press("End", 0)
	p.write(" too")
	p.click("#design")
	p.wait(`mode === 'design'`)
	p.expect("<ul><li>saved too</li></ul>\n")
}

// An input method writes by itself, the field reads what it wrote.
func TestComposition(t *testing.T) {
	p := openPage(t, "<p>x</p>")
	p.empty()
	p.write("# a")
	for _, part := range []string{"n", "に"} {
		p.send("Input.imeSetComposition", map[string]any{"text": part, "selectionStart": 1, "selectionEnd": 1})
	}
	p.send("Input.insertText", map[string]any{"text": "日本"})
	p.write("!")
	p.expect("<h2>a日本!</h2>\n")
}

// Whatever somebody does, the text can be edited again afterwards.
func TestNothingGetsLocked(t *testing.T) {
	p := openPage(t, "<p>x</p>")
	got := p.eval(`(() => {
		let seed = 1;
		const random = (n) => { seed = (seed * 48271) % 2147483647; return seed % n; };
		const words = ['a', '1.', '2. ', '* ', ' ', ' ', '*', '**', '# ', '## ', '- ', '1. ', '\\(', '\\)', '$$', '\u00a0', '3. ', 'b', '<', '&', '_'];
		for (let round = 0; round < 400; round++) {
			let last = '';
			const box = richField({ value: '', name: 'n', save: (text) => { last = text; } });
			document.body.append(box);
			const field = box.lastChild;
			const steps = [];
			field.focus();
			for (let i = 0; i < 30; i++) {
				const what = random(12);
				const input = (inputType, data) => field.dispatchEvent(new InputEvent('beforeinput', { inputType, data, cancelable: true, bubbles: true }));
				if (what === 0) input('insertParagraph');
				else if (what === 1) input('deleteContentBackward');
				else if (what === 2) input('historyUndo');
				else if (what === 3) box.querySelectorAll('[data-format]')[random(4)].click();
				else if (what === 4) {
					const end = field.value.length;
					const from = random(end + 1);
					field.setRangeText(words[random(words.length)], from, from);
				} else if (what === 5) {
					getSelection().modify('move', random(2) ? 'backward' : 'forward', 'character');
					field.selected();
				} else if (what === 6) {
					getSelection().modify('extend', 'backward', random(2) ? 'word' : 'line');
					field.selected();
				} else {
					const word = words[random(words.length)];
					for (const sign of word) {
						getSelection().rangeCount && input('insertText', sign === ' ' || sign === '*' ? sign : sign + ' ');
					}
				}
				field.dispatchEvent(new Event('change'));
				const html = slideHTML(last);
				const lines = slideLines(html);
				if (lines === null) return 'locked: ' + JSON.stringify([last, html]);
				if (slideHTML(lines) !== html) return 'not stable: ' + JSON.stringify([last, html, slideHTML(lines)]);
			}
			box.remove();
		}
		return 'fine';
	})()`)
	if got != "fine" {
		t.Error(got)
	}
}

// Looks at every formatted field of the sheet, without and with the cursor in
// it, and tells what the bar with the buttons covers and what moved.
const measureBars = `(async () => {
	const work = document.querySelector('#work');
	const rects = () => {
		const found = [];
		const add = (node, name, list) => { for (const r of list) if (r.width && r.height) found.push({ node, name, r }); };
		for (const node of work.querySelectorAll('*')) {
			if (node.closest('.formatbar, .formattools')) continue;
			if (node.matches('textarea, input, button, img, label, .rich')) add(node, node.localName + '.' + node.className + ' ' + (node.value || node.textContent).slice(0, 30), [node.getBoundingClientRect()]);
			for (const child of node.childNodes) {
				if (child.nodeType !== Node.TEXT_NODE || !child.data.trim()) continue;
				const range = document.createRange();
				range.selectNodeContents(child);
				add(child, 'text ' + child.data.slice(0, 30), range.getClientRects());
			}
		}
		return found;
	};
	const places = () => rects().map(({ name, r }) => [name.split(' ')[0], ...[r.x, r.y, r.width, r.height].map(Math.round)].join(' ')).join(';');
	const frame = () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
	const problems = new Set();
	const fields = [...work.querySelectorAll('.sheet .rich')];
	for (const [i, field] of fields.entries()) {
		// In the middle, and with the start of the field scrolled out of sight.
		for (const above of [work.clientHeight / 2, -60]) {
			document.activeElement.blur();
			await frame();
			work.scrollTop += field.getBoundingClientRect().top - work.getBoundingClientRect().top - above;
			await frame();
			const before = places(), height = work.scrollHeight, top = work.scrollTop;
			field.focus({ preventScroll: true });
			await frame();
			const where = 'field ' + i + ': ';
			if (places() !== before || work.scrollHeight !== height || work.scrollTop !== top) problems.add(where + 'focus moves the page');
			const bar = field.parentElement.querySelector('.formatbar');
			const b = bar.getBoundingClientRect();
			if (!b.width || !b.height || getComputedStyle(bar).visibility !== 'visible') problems.add(where + 'no bar');
			const sheet = work.getBoundingClientRect();
			if (b.left < sheet.left || b.right > sheet.left + work.clientWidth) problems.add(where + 'bar is cut off');
			const others = rects();
			const formula = document.querySelector('#formula');
			if (!formula.hidden) others.push({ name: 'formula button', r: formula.getBoundingClientRect() });
			for (const { name, r } of others) {
				if (Math.min(r.right, b.right) - Math.max(r.left, b.left) > .5 && Math.min(r.bottom, b.bottom) - Math.max(r.top, b.top) > .5) problems.add(where + 'bar covers ' + name);
			}
			field.blur();
			await frame();
			if (places() !== before || work.scrollHeight !== height) problems.add(where + 'blur moves the page');
		}
	}
	return fields.length + ' fields\n' + [...problems].join('\n');
})()`

// The bar with the buttons never lies on text or on a control, and nothing
// moves when a field gets or loses the cursor.
func TestBarCoversNothing(t *testing.T) {
	sentence := "Inhalte der Seite, a sentence that is long enough to go over several lines in a narrow window and to end close to its right edge. "
	short := "<p>Inhalte der Seite</p>"
	long := "<h2>" + sentence + "</h2>" + strings.Repeat("<p>"+sentence+"</p><p>"+strings.Repeat("word ", 40)+"</p>", 3)
	text := textPart("H5P.AdvancedText", short)
	title := "A very long title of a panel that reaches the right side of the sheet, where the buttons are shown"
	panel := func(html string) map[string]any {
		return map[string]any{"title": title, "content": textPart("H5P.AdvancedText", html)}
	}
	slideText := func(y int, html string) map[string]any {
		return map[string]any{"x": 5, "y": y, "width": 90, "height": 30, "action": textPart("H5P.AdvancedText", html)}
	}
	for _, place := range []struct {
		name, machine string
		values        map[string]any
		open          string // opens the part with the fields
		fields        int
	}{
		{"learning page", "H5P.Column", map[string]any{"content": []any{onColumn(text), onColumn(textPart("H5P.AdvancedText", long))}}, "", 2},
		{"book chapter", "H5P.InteractiveBook", map[string]any{"chapters": []any{map[string]any{"library": "H5P.Column", "subContentId": "22222222-2222-4222-8222-222222222222",
			"metadata": map[string]any{"contentType": "Column", "title": title, "license": "U"}, "params": map[string]any{"content": []any{onColumn(text), onColumn(text)}}}}}, "openSlide(0)", 2},
		{"slide", "H5P.CoursePresentation", map[string]any{"presentation/slides": []any{map[string]any{"elements": []any{slideText(5, short), slideText(50, long)}}}}, "openSlide(0)", 2},
		{"text in a video", "H5P.InteractiveVideo", map[string]any{
			"interactiveVideo/video/files": []any{map[string]any{"path": "https://example.com/a.mp4", "mime": "video/mp4", "copyright": map[string]any{"license": "U"}}},
			"interactiveVideo/assets": map[string]any{"interactions": []any{map[string]any{"duration": map[string]any{"from": 1, "to": 11}, "x": 5, "y": 5, "width": 40, "height": 10,
				"action": textPart("H5P.Text", short)}}}}, "openPoint(0)", 1},
		{"accordion", "H5P.Accordion", map[string]any{"panels": []any{panel(short), panel(long)}}, "", 2},
		{"essay", "H5P.Essay", map[string]any{"taskDescription": long, "solution": map[string]any{"sample": short}}, "", 2},
		{"timeline", "H5P.Timeline", map[string]any{"timeline": map[string]any{"headline": title, "text": short,
			"date": []any{map[string]any{"startDate": "1989", "headline": title, "text": short}}}}, "", 2},
		{"pictures with texts", "H5P.Agamotto", map[string]any{"items": []any{
			map[string]any{"labelText": "A", "description": short, "image": map[string]any{"params": map[string]any{"file": map[string]any{"path": "https://example.com/a.png", "mime": "image/png"}}}},
			map[string]any{"labelText": "B", "description": short}, map[string]any{"labelText": "C", "description": short}}}, "", 3},
	} {
		t.Run(place.name, func(t *testing.T) {
			p := openExercise(t, place.machine, place.values)
			// What comes in from below would count as moving.
			p.send("Emulation.setEmulatedMedia", map[string]any{"features": []any{map[string]any{"name": "prefers-reduced-motion", "value": "reduce"}}})
			for _, language := range []string{"en", "de"} {
				p.s.mu.Lock()
				p.s.settings.Language = language
				p.s.mu.Unlock()
				p.send("Page.reload", nil)
				p.wait(`document.readyState === 'complete' && typeof state === 'object' && !!state && document.documentElement.lang === ` + quoted(language) + ` && !!document.querySelector('.sheet')`)
				if place.open != "" {
					p.eval(`(` + place.open + `, 1)`)
				}
				for _, width := range []int{1200, 900, 600, 390} {
					p.send("Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": 800, "deviceScaleFactor": 1, "mobile": false})
					p.eval(`new Promise((done) => setTimeout(done, 100))`)
					got := p.eval(measureBars)
					if want := strconv.Itoa(place.fields) + " fields\n"; got != want {
						t.Errorf("%s, %d px: %s", language, width, got)
					}
				}
			}
		})
	}
}
