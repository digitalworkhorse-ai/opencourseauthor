package ai

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/zalando/go-keyring"
)

type fake struct {
	answer string
	err    error
}

func (f fake) Check(context.Context) error { return f.err }
func (f fake) Complete(context.Context, string, string, map[string]any) (string, error) {
	return f.answer, f.err
}

func TestMakeChecksTheDraft(t *testing.T) {
	for _, c := range []struct {
		kind   Kind
		answer string
		want   error
	}{
		{MultiChoice, `{"question":"Q","answers":[{"text":"a","correct":true},{"text":"b","correct":false}]}`, nil},
		{MultiChoice, "```json\n" + `{"question":"Q","answers":[{"text":"a","correct":true},{"text":"b"}]}` + "\n```", nil},
		{MultiChoice, `{"question":"Q","answers":[{"text":"a"},{"text":"b"}]}`, ErrFailed},
		{MultiChoice, `Sorry`, ErrFailed},
		{TrueFalse, `{"question":"","correct":true}`, ErrFailed},
		{Blanks, `{"question":"Q","sentences":["One *two* three"]}`, nil},
		{Blanks, `{"question":"Q","sentences":["One *two three"]}`, ErrFailed},
		{MarkWords, `{"question":"Q","sentences":["none"]}`, ErrFailed},
	} {
		if _, err := Make(t.Context(), fake{answer: c.answer}, Request{Kind: c.kind}); !errors.Is(err, c.want) {
			t.Errorf("%s %s: %v, want %v", c.kind, c.answer, err, c.want)
		}
	}
	if _, err := Make(t.Context(), fake{}, Request{Kind: "H5P.Chart"}); err == nil {
		t.Error("a kind without drafts was accepted")
	}
}

func TestClaude(t *testing.T) {
	status, answer := 200, ""
	var body map[string]any
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("key is missing")
		}
		json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, answer)
	}))
	defer s.Close()
	client := NewClaude("test-key", option.WithBaseURL(s.URL), option.WithMaxRetries(0))
	schema, _ := describe(TrueFalse)
	message := `{"type":"message","role":"assistant","content":[{"type":"text","text":"{}"}],"stop_reason":"%s"}`
	for _, c := range []struct {
		status int
		answer string
		want   error
	}{
		{200, fmt.Sprintf(message, "end_turn"), nil},
		{200, fmt.Sprintf(message, "refusal"), ErrRefused},
		{200, fmt.Sprintf(message, "schema_enforcement_failed"), ErrFailed},
		{401, `{"type":"error","error":{"type":"authentication_error","message":"x"}}`, ErrBadKey},
		{400, `{"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low"}}`, ErrLimit},
		{429, `{}`, ErrLimit},
		{529, `{}`, ErrOffline},
	} {
		status, answer = c.status, c.answer
		if got, err := client.Complete(t.Context(), "do", "topic", schema); !errors.Is(err, c.want) || err == nil && got != "{}" {
			t.Errorf("%d %s: %q %v, want %v", c.status, c.answer, got, err, c.want)
		}
	}
	config, _ := body["output_config"].(map[string]any)
	format, _ := config["format"].(map[string]any)
	if body["model"] != claudeModel || body["fallbacks"] != "default" || config["effort"] != "medium" || format["schema"] == nil {
		t.Errorf("request: %v", body)
	}
}

// testService plays the sign-in service and the API of OpenAI.
type testService struct {
	*httptest.Server
	key       *rsa.PrivateKey
	nonce     string
	challenge string
	scope     string
	audience  string
	refreshed int
	revoked   string
	request   map[string]any
	events    string
	published *rsa.PublicKey
}

func newService(t *testing.T) *testService {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	s := &testService{key: key, published: &key.PublicKey, scope: chatGPTScopes, audience: "oaiapp_1"}
	encode := base64.RawURLEncoding.EncodeToString
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/jwks.json", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{
			"kid": "k", "kty": "RSA", "n": encode(s.published.N.Bytes()), "e": encode(big.NewInt(int64(s.published.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("POST /api/accounts/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		access := "first"
		if r.Form.Get("grant_type") == "refresh_token" {
			if s.refreshed++; r.Form.Get("refresh_token") != "refresh-0" {
				w.WriteHeader(400)
				return
			}
			access = "second"
		} else if sum := sha256.Sum256([]byte(r.Form.Get("code_verifier"))); encode(sum[:]) != s.challenge || r.Form.Get("code") != "code" || r.Form.Get("client_id") != "oaiapp_1" {
			w.WriteHeader(400)
			return
		}
		claims, _ := json.Marshal(map[string]any{"iss": s.URL, "sub": "user", "aud": s.audience, "nonce": s.nonce, "exp": time.Now().Add(time.Hour).Unix()})
		unsigned := encode([]byte(`{"alg":"RS256","kid":"k"}`)) + "." + encode(claims)
		sum := sha256.Sum256([]byte(unsigned))
		signature, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
		json.NewEncoder(w).Encode(map[string]any{"access_token": access, "refresh_token": fmt.Sprint("refresh-", s.refreshed), "id_token": unsigned + "." + encode(signature), "expires_in": 3600, "scope": s.scope})
	})
	mux.HandleFunc("POST /api/accounts/oauth/revoke", func(w http.ResponseWriter, r *http.Request) { s.revoked = r.FormValue("token") })
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"models":[{"slug":"hidden","visibility":"hide"},{"slug":"good","visibility":"list"}]}`)
	})
	mux.HandleFunc("POST /v1/responses", func(w http.ResponseWriter, r *http.Request) {
		s.request = map[string]any{}
		json.NewDecoder(r.Body).Decode(&s.request)
		s.request["token"] = r.Header.Get("Authorization")
		io.WriteString(w, s.events)
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// browser signs in like a person would.
func (s *testService) browser(change func(url.Values)) func(string) {
	return func(address string) {
		u, _ := url.Parse(address)
		q := u.Query()
		s.nonce, s.challenge = q.Get("nonce"), q.Get("code_challenge")
		answer := url.Values{"code": {"code"}, "state": {q.Get("state")}, "client_id": {"oaiapp_1"}}
		change(answer)
		go http.Get(q.Get("redirect_uri") + "?state=wrong&code=evil")
		go http.Get(q.Get("redirect_uri") + "?" + answer.Encode())
	}
}

func TestChatGPT(t *testing.T) {
	s := newService(t)
	signIn := SignIn{Issuer: s.URL, Open: s.browser(func(url.Values) {})}
	account, err := signIn.Run(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if account.ClientID != "oaiapp_1" || account.AccessToken != "first" || account.HostID == "" {
		t.Errorf("account: %+v", account)
	}

	// An old token is renewed once and kept.
	account.Expires = time.Now()
	var saved Account
	client := NewChatGPT(signIn, *account, func(a Account) error { saved = a; return nil }).(*openAI)
	client.address = s.URL + "/v1"
	s.events = "event: x\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"{\\\"a\\\":\"}\n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"1}\"}\n\ndata: {\"type\":\"response.completed\"}\n\n"
	for range 2 {
		if got, err := client.Complete(t.Context(), "do", "topic", nil); err != nil || got != `{"a":1}` {
			t.Fatalf("%q %v", got, err)
		}
	}
	if s.refreshed != 1 || saved.RefreshToken != "refresh-1" || s.request["token"] != "Bearer second" {
		t.Errorf("renewed %d times, saved %+v, sent %v", s.refreshed, saved, s.request["token"])
	}
	if s.request["model"] != "good" || s.request["store"] != false || s.request["stream"] != true || s.request["text"] != nil {
		t.Errorf("request: %v", s.request)
	}
	s.events = "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"subscription_sharing_usage_limit_exceeded\"}}}\n\n"
	if _, err := client.Complete(t.Context(), "do", "topic", nil); !errors.Is(err, ErrLimit) {
		t.Error("limit:", err)
	}
	s.events = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"{\"}\n\n"
	if _, err := client.Complete(t.Context(), "do", "topic", nil); !errors.Is(err, ErrFailed) {
		t.Error("broken off:", err)
	}
	if err := signIn.End(t.Context(), &saved); err != nil || s.revoked != "refresh-1" {
		t.Error("end:", err, s.revoked)
	}
}

func TestChatGPTRejectsBadAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(*testService)
		answer  func(url.Values)
	}{
		"declined":      {answer: func(v url.Values) { v.Del("code"); v.Set("error", "access_denied") }},
		"no client id":  {answer: func(v url.Values) { v.Del("client_id") }},
		"no permission": {prepare: func(s *testService) { s.scope = "openid" }},
		"for another":   {prepare: func(s *testService) { s.audience = "other" }},
		"wrong signature": {prepare: func(s *testService) {
			other, _ := rsa.GenerateKey(rand.Reader, 2048)
			s.published = &other.PublicKey
		}},
	} {
		s := newService(t)
		if c.prepare != nil {
			c.prepare(s)
		}
		if c.answer == nil {
			c.answer = func(url.Values) {}
		}
		_, err := SignIn{Issuer: s.URL, Open: s.browser(c.answer)}.Run(t.Context(), nil)
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (SignIn{Open: func(string) {}}).Run(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Error("cancelled:", err)
	}
}

func TestKeychainKeepsLongSecrets(t *testing.T) {
	keyring.MockInit()
	long := strings.Repeat("x", partSize*3) + "end"
	for _, secret := range []string{long, "short", long[:partSize], ""} {
		if err := (Keychain{}).Set("a", secret); err != nil {
			t.Fatal(err)
		}
		if got, err := (Keychain{}).Get("a"); err != nil || got != secret {
			t.Errorf("%d characters came back as %d: %v", len(secret), len(got), err)
		}
	}
}
