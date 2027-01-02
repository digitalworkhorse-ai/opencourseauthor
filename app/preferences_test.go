package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	h5passets "github.com/digitalworkhorse-ai/opencourseauthor/third_party/h5p"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

const allOff = `{"language":"de","author":"  Ada Lovelace ","license":"CC BY-SA","retry":false,"solution":false}`

// full is a program with the real content types and its settings in a file.
func full(t *testing.T) *Server {
	t.Helper()
	s, err := New(h5passets.Files, h5passets.ContentTypes)
	if err != nil {
		t.Fatal(err)
	}
	s.UseSettings(filepath.Join(t.TempDir(), "settings.json"))
	t.Cleanup(s.Close)
	return s
}

func newestOf(t *testing.T, s *Server, machine string) string {
	t.Helper()
	for _, name := range s.types.Newest().Names() {
		if s.types[name].MachineName == machine {
			return name
		}
	}
	t.Fatal("no", machine)
	return ""
}

func shown(t *testing.T, s *Server) (p struct {
	Language, Author, License string
	Retry, Solution           bool
	Licenses                  []license
}) {
	t.Helper()
	if err := json.Unmarshal(request(s, "GET", "/api/preferences", "").Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPreferencesAreSavedOneByOne(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	one, two := window(t, file), window(t, file)
	one.types, two.types = full(t).types, full(t).types

	if got := shown(t, one); got.Language != "" || got.Author != "" || got.License != "" || !got.Retry || !got.Solution {
		t.Errorf("defaults: %+v", got)
	}
	do(t, one, "/api/preferences", `{"language":"de"}`)
	do(t, two, "/api/preferences", `{"author":" Ada "}`)
	do(t, one, "/api/preferences", `{"license":"CC0 1.0"}`)
	do(t, two, "/api/preferences", `{"retry":false}`)
	do(t, one, "/api/preferences", `{"solution":false}`)
	all := kept(t, file)
	want := preferences{"de", "Ada", "CC0 1.0", true, true}
	if all.preferences != want {
		t.Errorf("%+v", all.preferences)
	}
	if got := shown(t, two); got.Language != "de" || got.Author != "Ada" || got.License != "CC0 1.0" || got.Retry || got.Solution {
		t.Errorf("the other window: %+v", got)
	}
	// The defaults are written as nothing.
	do(t, one, "/api/preferences", `{"language":"","author":"","license":"","retry":true,"solution":true}`)
	if raw, _ := os.ReadFile(file); strings.TrimSpace(string(raw)) != "{}" {
		t.Error(string(raw))
	}
	for _, body := range []string{`{"language":"xx"}`, `{"license":"WTFPL"}`, `{"retry":"no"}`} {
		if w := request(one, "POST", "/api/preferences", body); w.Code == 200 {
			t.Error("taken:", body)
		}
	}
}

func TestLicensesAreThoseOfH5P(t *testing.T) {
	var codes []string
	for _, one := range licenseChoices(nil) {
		codes = append(codes, one.Value)
		if one.Label == "" {
			t.Error("no name:", one.Value)
		}
	}
	got := strings.Join(codes, ",")
	if got != "CC BY,CC BY-SA,CC BY-ND,CC BY-NC,CC BY-NC-SA,CC BY-NC-ND,CC0 1.0,CC PDM,GNU GPL,PD,ODC PDDL,C" {
		t.Error(got)
	}
}

func TestDamagedPreferencesLoseNothingElse(t *testing.T) {
	for _, damaged := range []string{
		`"exerciseLanguage":5,"author":["x"],"license":{},"noRetry":"yes","noSolution":1`,
		`"exerciseLanguage":"xx","author":null,"license":"WTFPL","noRetry":null,"noSolution":"true"`,
	} {
		file := filepath.Join(t.TempDir(), "settings.json")
		os.WriteFile(file, []byte(`{"language":"fr","toured":true,"recent":["a"],`+damaged+`}`), 0o600)
		s := full(t)
		s.UseSettings(file)
		if got := shown(t, s); got.Language != "" || got.Author != "" || got.License != "" || !got.Retry || !got.Solution {
			t.Errorf("%s: %+v", damaged, got)
		}
		do(t, s, "/api/preferences", `{"author":"Ada"}`)
		if all := kept(t, file); all.Language != "fr" || !all.Toured || len(all.Recent) != 1 || all.Author != "Ada" {
			t.Errorf("%s: %+v", damaged, all)
		}
		if left, _ := filepath.Glob(file + "*.damaged*"); len(left) > 0 {
			t.Error("set aside:", left)
		}
	}
}

func TestResetKeepsWhatIsNotAPreference(t *testing.T) {
	s := full(t)
	file := s.SettingsFile
	err := s.saveSettings(func(all *settings) error {
		*all = settings{Language: "de", AI: "claude", Toured: true, Material: []collection{{Name: "A"}}, Recent: []string{"a.h5p"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	others := map[string]string{"folder.json": `{"path":"x"}`, "design.json": `{}`}
	for name, text := range others {
		os.WriteFile(filepath.Join(filepath.Dir(file), name), []byte(text), 0o600)
	}
	do(t, s, "/api/preferences", allOff)
	if err := s.SetProtocol(true); err != nil {
		t.Fatal(err)
	}
	do(t, s, "/api/preferences/reset", `{}`)
	all := kept(t, file)
	if all.preferences != (preferences{}) || all.Language != "" || all.Protocol || s.ProtocolOn() {
		t.Errorf("not reset: %+v", all)
	}
	if all.AI != "claude" || !all.Toured || len(all.Material) != 1 || !slices.Equal(all.Recent, []string{"a.h5p"}) {
		t.Errorf("lost: %+v", all)
	}
	for name, text := range others {
		if raw, _ := os.ReadFile(filepath.Join(filepath.Dir(file), name)); string(raw) != text {
			t.Error(name, string(raw))
		}
	}
}

// buttonsOn lists the fields in content that still offer a button.
func buttonsOn(value any, at string) (on []string) {
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			on = append(on, buttonsOn(item, at)...)
		}
	case map[string]any:
		for key, inner := range v {
			switch key {
			case "enableRetry", "allowRetry", "showRetryButton", "summarySlideRetryButton", "enableSolutionsButton", "enableSolution", "enableShowSolution", "summarySlideSolutionButton":
				if inner != false {
					on = append(on, at+"/"+key)
				}
			case "showSolutionButton": // also the label of a button in MarkTheWords
				if inner == true || inner == "on" {
					on = append(on, at+"/"+key)
				}
			}
			on = append(on, buttonsOn(inner, at+"/"+key)...)
		}
	}
	return on
}

func contentOf(t *testing.T, s *Server) map[string]any {
	t.Helper()
	var content map[string]any
	if err := json.Unmarshal(s.pkg.Content(), &content); err != nil {
		t.Fatal(err)
	}
	return content
}

func TestNewExercisesGetThePreferences(t *testing.T) {
	s := full(t)
	do(t, s, "/api/preferences", allOff)
	for _, name := range s.types.Newest().Names() {
		if s.types[name].Runnable != 1 {
			continue
		}
		do(t, s, "/api/new", `{"library":"`+name+`","title":"T","language":"de"}`)
		if on := buttonsOn(contentOf(t, s), ""); len(on) > 0 {
			t.Error(name, "offers", on)
		}
		metadata, _ := json.Marshal(s.pkg.Metadata())
		for _, want := range []string{`"authors":[{"name":"Ada Lovelace","role":"Author"}]`, `"license":"CC BY-SA"`, `"licenseVersion":"4.0"`} {
			if !strings.Contains(string(metadata), want) {
				t.Error(name, "lacks", want, string(metadata))
			}
		}
		if !s.isFresh() || s.Unsaved() {
			t.Error(name, "is not fresh")
		}
		// No field that the type does not have.
		plain, err := h5p.Create("T", "de", s.types[name], s.types)
		if err != nil {
			t.Fatal(err)
		}
		var before map[string]any
		json.Unmarshal(plain.Content(), &before)
		for key := range contentOf(t, s) {
			if _, ok := before[key]; !ok && key != "override" {
				t.Error(name, "got the field", key)
			}
		}
	}
}

// A choice of the quiz would defeat the checkbox of a single question, so only
// the switches of the parts are set.
func TestPartsAreSwitchedOffWithoutOverride(t *testing.T) {
	s := full(t)
	do(t, s, "/api/preferences", allOff)
	for _, machine := range []string{"H5P.QuestionSet", "H5P.CoursePresentation", "H5P.InteractiveVideo"} {
		do(t, s, "/api/new", `{"library":"`+newestOf(t, s, machine)+`","title":"T","language":"en"}`)
		override, _ := contentOf(t, s)["override"].(map[string]any)
		if override["retryButton"] != nil || override["showSolutionButton"] != nil {
			t.Error(machine, override)
		}
	}
	// A question that is added gets the switches off, also after the page has
	// filled it in.
	do(t, s, "/api/new", `{"library":"`+newestOf(t, s, "H5P.QuestionSet")+`","title":"T","language":"en"}`)
	name := newestOf(t, s, "H5P.MultiChoice")
	part := request(s, "POST", "/api/part", `{"library":"`+name+`"}`).Body.String()
	if !strings.Contains(part, `"enableRetry":false`) || !strings.Contains(part, `"enableSolutionsButton":false`) {
		t.Error(part)
	}
	do(t, s, "/api/edits", `[{"path":["questions"],"value":[{"library":"`+name+`","params":{"behaviour":{"enableRetry":true}}}]}]`)
	do(t, s, "/api/fresh", `{}`)
	content := contentOf(t, s)
	params, _ := content["questions"].([]any)[0].(map[string]any)["params"].(map[string]any)
	behaviour, _ := params["behaviour"].(map[string]any)
	end, _ := content["endGame"].(map[string]any)
	if behaviour["enableRetry"] != false || behaviour["enableSolutionsButton"] != false || end["showRetryButton"] != false || end["showSolutionButton"] != false {
		t.Error(string(s.pkg.Content()))
	}
	override, _ := content["override"].(map[string]any)
	if override["retryButton"] != nil || override["showSolutionButton"] != nil {
		t.Error(override)
	}
}

// What the page fills in may replace fields, like the start of a picture pair.
func TestStartExamplesGetThePreferences(t *testing.T) {
	s := full(t)
	do(t, s, "/api/preferences", allOff)
	do(t, s, "/api/new", `{"library":"`+newestOf(t, s, "H5P.ImagePair")+`","title":"T","language":"en"}`)
	do(t, s, "/api/edits", `[{"path":["behaviour"],"value":{"allowRetry":true}}]`)
	w := request(s, "POST", "/api/fresh", `{}`)
	if !strings.Contains(w.Body.String(), `"fresh":true`) || len(buttonsOn(contentOf(t, s), "")) > 0 {
		t.Error(string(s.pkg.Content()))
	}
}

func TestDefaultPreferencesChangeNothing(t *testing.T) {
	s := full(t)
	for _, machine := range []string{"H5P.MultiChoice", "H5P.QuestionSet"} {
		do(t, s, "/api/new", `{"library":"`+newestOf(t, s, machine)+`","title":"T","language":"en"}`)
		plain, err := h5p.Create("T", "en", s.types[newestOf(t, s, machine)], s.types)
		if err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(plain.Metadata())
		b, _ := json.Marshal(s.pkg.Metadata())
		if !bytes.Equal(plain.Content(), s.pkg.Content()) || !bytes.Equal(a, b) {
			t.Error(machine, string(s.pkg.Content()), string(b))
		}
	}
}

func TestPreferencesLeaveOtherExercisesAlone(t *testing.T) {
	s := full(t)
	name := newestOf(t, s, "H5P.MultiChoice")
	path := filepath.Join(t.TempDir(), "mine.h5p")
	pkg, err := h5p.Create("Mine", "en", s.types[name], s.types)
	if err != nil {
		t.Fatal(err)
	}
	if err := pkg.Save(path); err != nil {
		t.Fatal(err)
	}
	pkg.Close()
	before, _ := os.ReadFile(path)

	do(t, s, "/api/preferences", allOff)
	if err := s.Open(path); err != nil {
		t.Fatal(err)
	}
	content := string(s.pkg.Content())
	// Its parts are as before, and marking it fresh changes nothing.
	do(t, s, "/api/fresh", `{}`)
	if string(s.pkg.Content()) != content || s.pkg.Dirty() {
		t.Error("changed on opening:", s.pkg.Content())
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Error("the file was written")
	}
	// Changing its type keeps what it has, and adds no author.
	do(t, s, "/api/new", `{"library":"`+newestOf(t, s, "H5P.QuestionSet")+`","title":"Mine","language":"en","keep":true}`)
	metadata, _ := json.Marshal(s.pkg.Metadata())
	if strings.Contains(string(metadata), "Ada") || strings.Contains(string(metadata), "CC BY") || contentOf(t, s)["endGame"].(map[string]any)["showRetryButton"] == false {
		t.Error(string(metadata), string(s.pkg.Content()))
	}
	// An example is ours, not one of the user.
	do(t, s, "/api/new", `{"library":"`+name+`","title":"Example","language":"en","example":true}`)
	metadata, _ = json.Marshal(s.pkg.Metadata())
	if strings.Contains(string(metadata), "Ada") || len(buttonsOn(contentOf(t, s), "")) == 0 {
		t.Error(string(metadata), string(s.pkg.Content()))
	}
}

func TestAssistantsGetThePreferences(t *testing.T) {
	s := full(t)
	do(t, s, "/api/preferences", allOff)

	// The folder with its own exercises.
	own := used{}
	libraries, _ := s.kinds(own)
	pkg, _, err := s.make(t.Context(), scriptedAI{new([]string)}, s.types[libraries["TrueFalse"]], ai.Choice{Title: "T", Language: "en"}, "fire", own)
	if err != nil {
		t.Fatal(err)
	}
	defer pkg.Close()
	metadata, _ := json.Marshal(pkg.Metadata())
	var content any
	json.Unmarshal(pkg.Content(), &content)
	if !strings.Contains(string(metadata), "Ada") || len(buttonsOn(content, "")) > 0 {
		t.Error(string(metadata), string(pkg.Content()))
	}

	// Other assistants, such as the Claude app.
	folder := t.TempDir()
	call, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "create_exercise", "arguments": map[string]any{
		"type": "TrueFalse", "title": "T", "language": "en", "steps": []ai.Step{{Op: "set", Path: "question", Value: `"<p>Why?</p>"`}}}}})
	var out bytes.Buffer
	if err := s.ServeTools(t.Context(), bytes.NewReader(append(call, '\n')), &out, folder); err != nil {
		t.Fatal(err, out.String())
	}
	made, err := h5p.Open(filepath.Join(folder, "T.h5p"))
	if err != nil {
		t.Fatal(err, out.String())
	}
	defer made.Close()
	metadata, _ = json.Marshal(made.Metadata())
	json.Unmarshal(made.Content(), &content)
	if !strings.Contains(string(metadata), "Ada") || len(buttonsOn(content, "")) > 0 {
		t.Error(string(metadata), string(made.Content()))
	}
}

// In the page: the settings, what they make, and the way back.
func TestPreferencesInThePage(t *testing.T) {
	p := openExercise(t, "H5P.MultiChoice", nil)
	p.s.UseSettings(filepath.Join(t.TempDir(), "settings.json"))
	choose := func(id, value string) {
		p.eval(`(() => { const c = $(` + quoted(id) + `); c.value = ` + quoted(value) + `; c.dispatchEvent(new Event('change')); })()`)
		p.wait(`queue.then(() => true)`)
	}
	p.click("#gear")
	p.wait(`!!$('preferredlicense') && !$('preferredlicense').disabled`)
	choose("preferredlanguage", "de")
	choose("preferredlicense", "CC BY")
	p.click("#preferredretry")
	p.wait(`queue.then(() => preferred.retry === false)`)
	p.into("#preferredauthor")
	p.write("Ada")
	p.press("Escape", 0) // the name is saved on the way out
	p.wait(`queue.then(() => preferred.author === 'Ada')`)

	// Every start that the page has, and the list of types.
	for _, machine := range []string{"ImagePair", "QuestionSet", "InteractiveBook", "CoursePresentation", "InteractiveVideo"} {
		p.eval(`types.find((n) => n.startsWith('H5P.` + machine + ` ')) && createFile(typeLibrary(` + quoted(machine) + `), 'T')`)
		p.wait(`queue.then(() => state.library.startsWith('H5P.` + machine + ` '))`)
		var content any
		json.Unmarshal(p.s.pkg.Content(), &content)
		if on := buttonsOn(content, ""); slices.ContainsFunc(on, func(at string) bool { return strings.Contains(at, "Retry") }) {
			t.Error(machine, on)
		}
		p.is(`state.fresh && state.language === 'de' && JSON.stringify(state.content) === JSON.stringify(` + string(p.s.pkg.Content()) + `)`)
	}
	p.eval(`newFile()`)
	p.wait(`queue.then(() => $('newlanguage')?.value === 'de')`)

	// No choice of the quiz stands above the checkbox of a question.
	p.eval(`createFile(typeLibrary('QuestionSet'), 'T')`)
	p.wait(`queue.then(() => state.library.startsWith('H5P.QuestionSet ') && !state.content.override?.retryButton)`)

	p.click("#gear")
	p.wait(`$('preferredauthor')?.value === 'Ada' && $('preferredlicense').value === 'CC BY' && !$('preferredretry').checked && $('preferredsolution').checked`)
	p.click("#reset")
	p.wait(`!!document.querySelector('dialog[open]')`)
	p.press("Escape", 0)
	p.wait(`!document.querySelector('dialog')`)
	p.is(`preferred.author === 'Ada' && inSettings()`)
	p.click("#reset")
	p.eval(`window.old = true`)
	p.click("#resetnow")
	p.wait(`typeof old === 'undefined' && typeof inSettings === 'function' && inSettings() && $('preferredauthor')?.value === '' && $('preferredretry').checked`)
}

// In the browser, somebody can refuse the reload after a reset. The page then
// stays, and must show what counts from now on.
func TestResetShowsWithoutTheReload(t *testing.T) {
	p := openExercise(t, "H5P.MultiChoice", nil)
	p.s.UseSettings(filepath.Join(t.TempDir(), "settings.json"))
	p.eval(`call('/api/preferences', { language: 'de', author: 'Ada', license: 'CC BY', retry: false, solution: false }).then(() => 1)`)
	p.eval(`newFile()`)
	p.wait(`queue.then(() => $('newlanguage')?.value === 'de')`)
	p.click("#gear")
	p.wait(`$('preferredauthor')?.value === 'Ada' && !$('preferredretry').checked`)

	p.send("Page.enable", nil)
	p.eval(`window.old = true, addEventListener('beforeunload', (event) => event.preventDefault())`)
	p.click("#reset")
	p.click("#resetnow")
	p.stay()
	p.is(`old && inSettings()`)
	p.is(`$('preferredlanguage').value === '' && $('preferredauthor').value === '' && $('preferredlicense').value === ''`)
	p.is(`$('preferredretry').checked && $('preferredsolution').checked`)
	p.is(`$('newlanguage').value === 'en'`) // the list behind the settings
}
