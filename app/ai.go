//go:build !js

// The AI services do not accept requests from other websites, so the editor in
// a browser works without them.

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
	"github.com/digitalworkhorse-ai/opencourseauthor/h5p"
)

// Pages that the program may open in the browser.
var webPages = map[string]string{
	"claude":     "https://platform.claude.com/settings/keys",
	"claudecode": "https://code.claude.com/docs/en/quickstart",
	"openai":     "https://platform.openai.com/api-keys",
	"chatgpt":    "https://chatgpt.com/#settings/Usage",
}

// feedbackPage is the section of the website where people say what they miss.
// It exists in German and in English. web/editor/web.js has the same addresses
// for the browser.
func feedbackPage(language string) string {
	if language == "de" {
		return "https://opencourseauthor.com/#mitreden"
	}
	return "https://opencourseauthor.com/en/#feedback"
}

var providerNames = map[string]string{ai.Claude: "Claude", ai.ClaudeCode: "Claude Code", ai.OpenAI: "OpenAI", ai.ChatGPT: "ChatGPT"}

// assistant is the connection to an AI provider. Keys and sign-ins never
// reach the page.
type assistant struct {
	mu      sync.Mutex // one request at a time, because renewed sign-ins replace the old ones
	secrets ai.Store
	signIn  ai.SignIn
	// client makes the client of a provider. Tests replace it.
	client func(provider, secret string) (ai.Client, error)
	// The content before and after the last change, so that the user can compare.
	before, after []byte
	chosen        chosen // the folder that the user chose last, see chosen.go
}

// UseAI turns on drafts. secrets keeps the keys, open opens the browser.
func (s *Server) UseAI(secrets ai.Store, open func(address string)) {
	s.assistant.secrets = secrets
	s.assistant.signIn = ai.SignIn{Open: open}
	s.assistant.client = s.assistant.newClient
	for pattern, handler := range map[string]http.HandlerFunc{
		"GET /api/ai": s.aiState, "POST /api/ai/connect": s.aiConnect, "POST /api/ai/disconnect": s.aiDisconnect,
		"POST /api/ai/choose": s.aiChoose, "POST /api/ai/change": s.aiChange, "POST /api/ai/show": s.aiShow, "POST /api/ai/browse": s.aiBrowse,
		"POST /api/ai/bundle": s.exportBundle, "GET /api/ai/folder": s.folderState, "POST /api/ai/folder": s.changeFolder,
		"POST /api/ai/chosen": s.chooseFolder, "POST /api/ai/chosen/read": s.readFolder,
		"POST /api/ai/chosen/check": s.checkChosen, "POST /api/ai/chosen/start": s.startChosen,
	} {
		s.mux.HandleFunc(pattern, handler)
	}
}

func (a *assistant) newClient(provider, secret string) (ai.Client, error) {
	switch provider {
	case ai.Claude:
		return ai.NewClaude(secret), nil
	case ai.ClaudeCode:
		return ai.NewClaudeCode()
	case ai.OpenAI:
		return ai.NewOpenAI(secret), nil
	case ai.ChatGPT:
		var account ai.Account
		if err := json.Unmarshal([]byte(secret), &account); err != nil || account.RefreshToken == "" {
			return nil, ai.ErrNotConnected
		}
		return ai.NewChatGPT(a.signIn, account, a.keep), nil
	}
	return nil, ai.ErrNotConnected
}

func (a *assistant) keep(account ai.Account) error {
	raw, err := json.Marshal(account)
	if err != nil {
		return err
	}
	return a.secrets.Set(ai.ChatGPT, string(raw))
}

func (s *Server) aiProvider() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings.AI
}

func (s *Server) setAIProvider(provider string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveSettings(func(all *settings) error {
		all.AI = provider
		return nil
	})
}

func (s *Server) aiState(w http.ResponseWriter, r *http.Request) {
	provider := s.aiProvider()
	reply(w, map[string]string{"provider": provider, "name": providerNames[provider]})
}

func failAI(w http.ResponseWriter, err error) {
	if errors.Is(err, context.Canceled) {
		return // the page does not wait any more
	}
	log.Print("ai: ", err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadGateway)
	json.NewEncoder(w).Encode(map[string]string{"reason": ai.Key(err)})
}

func (s *Server) aiConnect(w http.ResponseWriter, r *http.Request) {
	var body struct{ Provider, Key string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body); err != nil || providerNames[body.Provider] == "" {
		fail(w, http.StatusBadRequest, errors.New("unknown provider"))
		return
	}
	a := &s.assistant
	if !a.mu.TryLock() {
		failAI(w, ai.ErrFailed)
		return
	}
	defer a.mu.Unlock()
	if body.Provider == ai.ChatGPT {
		var known *ai.Account
		if secret, err := a.secrets.Get(ai.ChatGPT); err == nil && secret != "" {
			known = &ai.Account{}
			if json.Unmarshal([]byte(secret), known) != nil {
				known = nil
			}
		}
		account, err := a.signIn.Run(r.Context(), known)
		if err == nil {
			err = a.keep(*account)
		}
		if err != nil {
			failAI(w, err)
			return
		}
	} else {
		key := strings.TrimSpace(body.Key)
		if body.Provider == ai.ClaudeCode {
			key = ""
		} else if key == "" || strings.ContainsAny(key, " \r\n\t") {
			failAI(w, ai.ErrBadKey)
			return
		}
		client, err := a.client(body.Provider, key)
		if err == nil {
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			err = client.Check(ctx)
		}
		if err == nil && key != "" {
			err = a.secrets.Set(body.Provider, key)
		}
		if err != nil {
			failAI(w, err)
			return
		}
	}
	if err := s.setAIProvider(body.Provider); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.aiState(w, r)
}

func (s *Server) aiDisconnect(w http.ResponseWriter, r *http.Request) {
	a := &s.assistant
	a.mu.Lock()
	defer a.mu.Unlock()
	provider := s.aiProvider()
	left := ""
	if provider == ai.ChatGPT {
		var account ai.Account
		if secret, err := a.secrets.Get(provider); err == nil && json.Unmarshal([]byte(secret), &account) == nil {
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			defer cancel()
			if err := a.signIn.End(ctx, &account); err != nil {
				log.Print("ai: the sign-in was only removed here: ", err)
			}
			// The next sign-in on this computer needs these names.
			raw, _ := json.Marshal(ai.Account{HostID: account.HostID, ClientID: account.ClientID})
			left = string(raw)
		}
	}
	if provider != "" && provider != ai.ClaudeCode {
		if err := a.secrets.Set(provider, left); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	if err := s.setAIProvider(""); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.aiState(w, r)
}

var errChanged = errors.New("the exercise was changed in the meantime")

// aiChange lets the provider change the open exercise. The answer has the note
// for the user. The new state comes from /api/state.
func (s *Server) aiChange(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Task, Open string
		Plan       []string // what the user agreed to
		Check      bool     // look for mistakes instead
		Keep       bool     // compare with the content before the last change
		selection           // documents of a chosen folder instead of My material
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || strings.TrimSpace(body.Task) == "" && !body.Check && body.Folder == "" {
		fail(w, http.StatusBadRequest, errors.New("no task"))
		return
	}
	own, task, err := s.requestMaterial(r.Context(), body.selection, body.Task)
	if err != nil {
		failChosen(w, err)
		return
	}
	body.Task = withPlan(task, body.Plan)
	s.mu.RLock()
	provider, pkg, main, libs := s.settings.AI, s.pkg, (*h5p.Library)(nil), s.libs
	var request ai.Request
	var content []byte
	if pkg != nil {
		main = s.mainLibrary()
	}
	if main != nil {
		content = pkg.Content()
		var brief json.RawMessage
		brief, err = main.Brief(content, libs)
		request = ai.Request{
			Task: body.Task, Open: body.Open, New: s.isFresh(), Check: body.Check, Language: pkg.Language(main, libs),
			Form: main.Outline(libs), Content: string(brief),
		}
	}
	s.mu.RUnlock()
	if main == nil || err != nil {
		fail(w, http.StatusConflict, errNoPackage)
		return
	}

	request.Material = own.text(body.Task, request.Content)

	a := &s.assistant
	if err := a.take(r.Context()); err != nil {
		failAI(w, err)
		return
	}
	defer a.mu.Unlock()
	client, err := a.connected(provider)
	next, answer, missing := content, ai.Answer{}, ""
	files := map[string]wished{}
	if err == nil {
		next, answer, missing, err = s.write(r.Context(), client, request, main, libs, content, files, own)
	}
	if err != nil {
		failAI(w, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pkg != pkg || !bytes.Equal(pkg.Content(), content) {
		fail(w, http.StatusConflict, errChanged)
		return
	}
	// A new exercise, and the check that follows: what the assistant has added
	// gets the preferences too.
	if request.New || body.Check && body.Keep {
		if next, err = s.buttons.Off(next, main, libs); err != nil {
			fail(w, http.StatusUnprocessableEntity, err)
			return
		}
	}
	if err := addWishes(pkg, next, files); err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	if err := s.history.Record(pkg, func() error { return s.takeOver(next) }); err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	if !body.Keep || !bytes.Equal(a.after, content) {
		a.before = content
	}
	a.after = pkg.Content()
	s.keepSoon()
	reply(w, map[string]any{"note": answer.Note, "sources": own.sources(answer), "missing": missing, "changed": !bytes.Equal(a.before, a.after)})
}

// write lets the provider change content. files gets the pictures and videos
// that the new content uses. missing is a key of texts.page.pictures if a
// picture could not be had.
func (s *Server) write(ctx context.Context, client ai.Client, request ai.Request, main *h5p.Library, libs h5p.Libraries, content []byte, files map[string]wished, own used) (next []byte, answer ai.Answer, missing string, err error) {
	next = content
	var first []byte // the first answer in which a picture was missing
	var lacked lack
	answer, err = ai.Make(ctx, recordedAI{client, s}, request, func(proposed []ai.Step) error {
		changed, now, err := s.apply(ctx, main, libs, content, proposed, request.Language, files, own)
		switch {
		case err != nil:
			return err
		case first == nil && len(now.why) > 0:
			first, next, lacked = changed, changed, now
			return fmt.Errorf("%w: %s. The other pictures are there, keep them", ai.ErrIncomplete, strings.Join(now.why, "; "))
		case first != nil && (len(proposed) == 0 || pictures(changed, first, files) < pictures(first, first, files)):
			return errors.New("pictures that were there are gone")
		}
		// Without other words for it, the picture is still missing.
		if first != nil && len(now.why) == 0 && pictures(changed, changed, files) >= pictures(first, first, files)+len(lacked.why) {
			lacked = lack{}
		}
		lacked.busy = lacked.busy || now.busy
		if len(lacked.why) == 0 {
			lacked = now
		}
		next = changed
		return nil
	})
	if err != nil {
		return content, answer, "", err
	}
	return next, answer, lacked.key(), nil
}

// pictures counts the files that are in content and also in among.
func pictures(content, among []byte, files map[string]wished) int {
	count := 0
	for _, wish := range files {
		name := []byte(wish.file["path"].(string))
		if wish.why == nil && bytes.Contains(content, name) && bytes.Contains(among, name) {
			count++
		}
	}
	return count
}

// lack tells which pictures could not be had.
type lack struct {
	why  []string // for the assistant, one for each picture
	busy bool     // Wikimedia is overloaded
}

// key is what the user is told, a key of texts.page.pictures.
func (l lack) key() string {
	switch {
	case l.busy:
		return "busy"
	case len(l.why) > 0:
		return "missing"
	}
	return ""
}

// lacking looks which wishes in the steps have no picture.
func lacking(steps []h5p.Step, files map[string]wished) (l lack) {
	for _, words := range slices.Sorted(maps.Keys(files)) {
		wish := files[words]
		mark := []byte(`"` + wish.file["path"].(string) + `"`)
		if wish.why == nil || !slices.ContainsFunc(steps, func(step h5p.Step) bool { return bytes.Contains(step.Value, mark) }) {
			continue
		}
		why := fmt.Sprintf("the picture for %q cannot be loaded, leave it out", words)
		switch {
		case errors.Is(wish.why, errBusy):
			why, l.busy = fmt.Sprintf("no picture for %q, because Wikimedia Commons is busy, leave it out", words), true
		case wish.why == errNoPicture:
			why = fmt.Sprintf("no picture was found for %q, use fewer or other words or leave it out", words)
		}
		l.why = append(l.why, why)
	}
	return l
}

// apply carries out steps on content and gets the files that they ask for.
// Pictures that cannot be had are left out.
func (s *Server) apply(ctx context.Context, main *h5p.Library, libs h5p.Libraries, content []byte, proposed []ai.Step, language string, files map[string]wished, own used) ([]byte, lack, error) {
	steps := make([]h5p.Step, len(proposed))
	for i, p := range proposed {
		value := json.RawMessage(p.Value)
		if !json.Valid(value) { // a text without the quotes
			value, _ = json.Marshal(p.Value)
		}
		steps[i] = h5p.Step{Op: p.Op, Path: p.Path, Value: value}
	}
	var known []map[string]any
	err := s.findPictures(ctx, steps, files, own.pictures)
	for _, wish := range files {
		known = append(known, wish.file)
	}
	if err == nil {
		content, err = main.Change(content, steps, language, libs, known...)
	}
	missing := lacking(steps, files)
	if len(missing.why) > 0 {
		s.record("missing", map[string]any{"why": missing.why})
	}
	if err != nil {
		s.record("refused", map[string]any{"why": err.Error()})
	}
	return content, missing, err
}

func addWishes(pkg *h5p.Package, content []byte, files map[string]wished) error {
	for _, wish := range files {
		name := wish.file["path"].(string)
		if bytes.Contains(content, []byte(name)) {
			if err := pkg.AddMedia(name, wish.data); err != nil {
				return err
			}
		}
	}
	return nil
}

// findPictures looks for the pictures that the steps ask for.
func (s *Server) findPictures(ctx context.Context, steps []h5p.Step, files map[string]wished, own map[string]string) error {
	for i, step := range steps {
		if !bytes.Contains(step.Value, []byte(`"search"`)) {
			continue
		}
		var value any
		if json.Unmarshal(step.Value, &value) != nil {
			continue
		}
		value, err := s.commons.findWishes(ctx, value, files, own)
		if err != nil {
			return err
		}
		if steps[i].Value, err = json.Marshal(value); err != nil {
			return err
		}
	}
	return nil
}

// take waits until no other request is running.
func (a *assistant) take(ctx context.Context) error {
	for !a.mu.TryLock() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return nil
}

// connected makes the client for the account of the user.
func (a *assistant) connected(provider string) (ai.Client, error) {
	if provider == "" {
		return nil, ai.ErrNotConnected
	}
	if provider == ai.ClaudeCode { // it has its own sign-in
		return a.client(provider, "")
	}
	secret, err := a.secrets.Get(provider)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, ai.ErrNotConnected
	}
	return a.client(provider, secret)
}

// Content types that an assistant can write.
var writable = []ai.Kind{
	{Name: "QuestionSet", About: "several questions of different kinds in a row, the usual choice for a quiz or test"},
	{Name: "MultiChoice", About: "exactly one question with one or more correct answers"},
	{Name: "TrueFalse", About: "exactly one statement that is right or wrong"},
	{Name: "SingleChoiceSet", About: "several quick questions with one correct answer each"},
	{Name: "Blanks", About: "sentences with gaps, type the missing words"},
	{Name: "DragText", About: "a text with gaps, drag the words into them"},
	{Name: "MarkTheWords", About: "find certain words in a text"},
	{Name: "Summary", About: "pick the right statements to build a summary"},
	{Name: "Essay", About: "write a free text and get feedback on keywords"},
	{Name: "SortParagraphs", About: "bring steps or paragraphs into the right order"},
	{Name: "Dialogcards", About: "cards to turn over, for vocabulary and terms"},
	{Name: "Crossword", About: "crossword from words and clues"},
	{Name: "FindTheWords", About: "find hidden words in a grid of letters"},
	{Name: "ArithmeticQuiz", About: "sums against the clock"},
	{Name: "Accordion", About: "information in texts to fold out, without questions"},
	{Name: "Timeline", About: "events in order of time"},
	{Name: "Chart", About: "bars or pie from numbers"},
	{Name: "DocumentationTool", About: "guided form for goals and reflection"},
	{Name: "StructureStrip", About: "write a longer text section by section, with hints and lengths"},
	{Name: "PersonalityQuiz", About: "the answers decide which type fits the learner, nothing is right or wrong"},
	{Name: "SpeakTheWordsSet", About: "answer by speaking into the microphone, only if the task asks for it"},
	{Name: "Column", About: "a page to learn from: texts and exercises below each other"},
	{Name: "CoursePresentation", About: "slides with texts and questions, whenever the task says presentation or slides"},
	{Name: "MemoryGame", About: "find pairs of pictures, only for things that can be seen"},
	{Name: "ImagePair", About: "drag a picture to the one that belongs to it"},
	{Name: "ImageSequencing", About: "bring pictures into the right order, for steps that can be seen"},
	{Name: "ImageSlider", About: "gallery to go through pictures, without questions"},
	{Name: "GuessTheAnswer", About: "look at one picture, guess, and turn the answer over"},
	{Name: "ImageHotspots", About: "one picture with points that open a text"},
	{Name: "InteractiveBook", About: "several chapters with texts and exercises, only for long material"},
}

// aiChoose picks the content type for a new exercise.
func (s *Server) aiChoose(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Task string
		selection
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || strings.TrimSpace(body.Task) == "" && body.Folder == "" {
		fail(w, http.StatusBadRequest, errors.New("no task"))
		return
	}
	own, task, err := s.requestMaterial(r.Context(), body.selection, body.Task)
	if err != nil {
		failChosen(w, err)
		return
	}
	body.Task = task
	libraries, kinds := s.kinds(own)
	text := own.text(body.Task, "")
	s.mu.RLock()
	provider := s.settings.AI
	s.mu.RUnlock()
	a := &s.assistant
	if err := a.take(r.Context()); err != nil {
		failAI(w, err)
		return
	}
	defer a.mu.Unlock()
	client, err := a.connected(provider)
	var choice ai.Choice
	if err == nil {
		choice, err = ai.Choose(r.Context(), recordedAI{client, s}, body.Task, text, kinds)
	}
	if err != nil {
		failAI(w, err)
		return
	}
	points := choice.Points[:min(len(choice.Points), 12)]
	reply(w, map[string]any{"kind": choice.Kind, "library": libraries[choice.Kind], "title": choice.Title, "language": choice.Language, "points": append([]string{}, points...),
		"kinds": libraries, "cost": s.cost(provider, s.types[libraries[choice.Kind]], len(text)+len(body.Task))})
}

// kinds returns what an assistant can make, and the library of each.
func (s *Server) kinds(own used) (libraries map[string]string, kinds []ai.Kind) {
	libraries = map[string]string{}
	newest := s.types.Newest()
	possible := writable
	if (&own).hasVideo() {
		possible = append(slices.Clone(writable), ai.Kind{Name: "InteractiveVideo", About: "questions and notes in a video, only if the MATERIAL names a fitting video"})
	}
	for _, kind := range possible {
		for _, lib := range newest {
			if lib.MachineName == "H5P."+kind.Name && lib.Runnable == 1 {
				libraries[kind.Name] = lib.String()
				kinds = append(kinds, kind)
			}
		}
	}
	return libraries, kinds
}

// cost estimates writing and checking a new exercise in US dollars.
func (s *Server) cost(provider string, lib *h5p.Library, letters int) float64 {
	const requests = 2
	return ai.Cost(provider, requests*(len(lib.Outline(s.types))+letters), requests)
}

// takeOver replaces the content and adds the libraries it needs.
func (s *Server) takeOver(content []byte) error {
	before := s.pkg.Content()
	err := s.pkg.SetContent(content)
	if err == nil {
		if err = s.pkg.AddLibraries(s.libs); err != nil {
			s.pkg.SetContent(before)
		}
	}
	return err
}

// aiShow switches between the content before and after the last change. What
// is shown stays.
func (s *Server) aiShow(w http.ResponseWriter, r *http.Request) {
	change(s, w, r, func(body struct{ Before bool }) error {
		from, to := s.assistant.before, s.assistant.after
		if body.Before {
			from, to = to, from
		}
		if to == nil || !bytes.Equal(s.pkg.Content(), from) {
			return errChanged
		}
		return s.takeOver(to)
	})
}

func (s *Server) aiBrowse(w http.ResponseWriter, r *http.Request) {
	var body struct{ Page string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body)
	address := webPages[body.Page]
	if body.Page == "feedback" {
		s.mu.RLock()
		address = feedbackPage(s.language)
		s.mu.RUnlock()
	}
	if address == "" {
		fail(w, http.StatusNotFound, errors.New("unknown page"))
		return
	}
	s.assistant.signIn.Open(address)
	reply(w, map[string]any{})
}
