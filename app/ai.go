//go:build !js

// The AI services do not accept requests from other websites, so the editor in
// a browser works without them.

package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
)

// Pages that the program may open in the browser.
var webPages = map[string]string{
	"claude":  "https://platform.claude.com/settings/keys",
	"openai":  "https://platform.openai.com/api-keys",
	"chatgpt": "https://chatgpt.com/#settings/Usage",
}

var providerNames = map[string]string{ai.Claude: "Claude", ai.OpenAI: "OpenAI", ai.ChatGPT: "ChatGPT"}

// assistant is the connection to an AI provider. Keys and sign-ins never
// reach the page.
type assistant struct {
	mu      sync.Mutex // one request at a time, because renewed sign-ins replace the old ones
	secrets ai.Store
	signIn  ai.SignIn
	// client makes the client of a provider. Tests replace it.
	client func(provider, secret string) (ai.Client, error)
}

// UseAI turns on drafts. secrets keeps the keys, open opens the browser.
func (s *Server) UseAI(secrets ai.Store, open func(address string)) {
	s.assistant.secrets = secrets
	s.assistant.signIn = ai.SignIn{Open: open}
	s.assistant.client = s.assistant.newClient
	for pattern, handler := range map[string]http.HandlerFunc{
		"GET /api/ai": s.aiState, "POST /api/ai/connect": s.aiConnect, "POST /api/ai/disconnect": s.aiDisconnect,
		"POST /api/ai/draft": s.aiDraft, "POST /api/ai/browse": s.aiBrowse,
	} {
		s.mux.HandleFunc(pattern, handler)
	}
}

func (a *assistant) newClient(provider, secret string) (ai.Client, error) {
	switch provider {
	case ai.Claude:
		return ai.NewClaude(secret), nil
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
	s.settings.AI = provider
	return s.saveSettings()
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
		if key == "" || strings.ContainsAny(key, " \r\n\t") {
			failAI(w, ai.ErrBadKey)
			return
		}
		client, err := a.client(body.Provider, key)
		if err == nil {
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			err = client.Check(ctx)
		}
		if err == nil {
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
	if provider != "" {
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

// aiDraft returns a draft as plain text. The page puts it into the exercise
// like something that was typed.
func (s *Server) aiDraft(w http.ResponseWriter, r *http.Request) {
	var body struct{ Topic, Kind string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<18)).Decode(&body); err != nil || strings.TrimSpace(body.Topic) == "" {
		fail(w, http.StatusBadRequest, errors.New("no topic"))
		return
	}
	s.mu.RLock()
	request, provider := ai.Request{Topic: body.Topic}, s.settings.AI
	if body.Kind != "" { // an exercise inside a video
		request.Kind = ai.Kind(body.Kind)
	}
	if s.pkg != nil {
		request.Kind = ai.Kind(s.pkg.Manifest.MainLibrary)
		if main := s.mainLibrary(); main != nil {
			request.Language = s.pkg.Language(main, s.libs)
		}
	}
	s.mu.RUnlock()

	a := &s.assistant
	if !a.mu.TryLock() {
		failAI(w, ai.ErrFailed)
		return
	}
	defer a.mu.Unlock()
	secret := ""
	var err error
	if provider != "" {
		secret, err = a.secrets.Get(provider)
	}
	if err == nil && secret == "" {
		err = ai.ErrNotConnected
	}
	var client ai.Client
	if err == nil {
		client, err = a.client(provider, secret)
	}
	var draft *ai.Draft
	if err == nil {
		draft, err = ai.Make(r.Context(), client, request)
	}
	if err != nil {
		failAI(w, err)
		return
	}
	reply(w, draft)
}

func (s *Server) aiBrowse(w http.ResponseWriter, r *http.Request) {
	var body struct{ Page string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body)
	address := webPages[body.Page]
	if address == "" {
		fail(w, http.StatusNotFound, errors.New("unknown page"))
		return
	}
	s.assistant.signIn.Open(address)
	reply(w, map[string]any{})
}
