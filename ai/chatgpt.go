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
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Sign in with ChatGPT for open source programs that run on the computer of
// the user, see https://developers.openai.com/siwc/token-sharing-open-source.
const (
	chatGPTIssuer  = "https://auth.openai.com"
	chatGPTNewID   = "dynamic_agent_client" // only for the first sign-in
	chatGPTUse     = "chatgpt.tokens.use.direct"
	chatGPTScopes  = "openid profile email offline_access resource.invoke " + chatGPTUse
	chatGPTProgram = "OpenCourseAuthor"
	signInTime     = 10 * time.Minute
)

// Account is a ChatGPT sign-in. It is kept in the password store.
type Account struct {
	HostID       string    `json:"host_id"`
	ClientID     string    `json:"client_id"`
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	Expires      time.Time `json:"expires"`
}

// SignIn talks to the sign-in service.
type SignIn struct {
	Issuer string               // address of the service, for tests
	Open   func(address string) // opens the browser
}

type tokens struct {
	Access    string `json:"access_token"`
	Refresh   string `json:"refresh_token"`
	ID        string `json:"id_token"`
	ExpiresIn int    `json:"expires_in"`
	Scope     string `json:"scope"`
}

func (s SignIn) issuer() string {
	if s.Issuer != "" {
		return s.Issuer
	}
	return chatGPTIssuer
}

// Run opens the browser and waits until the user has signed in there. known
// is an earlier sign-in on this computer or nil.
func (s SignIn) Run(ctx context.Context, known *Account) (*Account, error) {
	ctx, cancel := context.WithTimeout(ctx, signInTime)
	defer cancel()
	account := &Account{HostID: "urn:uuid:" + newUUID(), ClientID: ""}
	if known != nil && known.HostID != "" {
		account.HostID, account.ClientID = known.HostID, known.ClientID
	}
	listener, err := net.Listen("tcp", "127.0.0.1:1455")
	if err != nil {
		if listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return nil, err
		}
	}
	defer listener.Close()
	redirect := "http://" + listener.Addr().String() + "/auth/callback"
	state, nonce, verifier := rand.Text(), rand.Text(), rand.Text()+rand.Text()
	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id": {account.ClientID}, "ext_agent_host_id": {account.HostID},
		"response_type": {"code"}, "redirect_uri": {redirect}, "scope": {chatGPTScopes}, "resource": {openAIAddress},
		"state": {state}, "nonce": {nonce},
		"code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	if account.ClientID == "" {
		query.Set("client_id", chatGPTNewID)
		query.Set("agent_name_hint", chatGPTProgram)
	}

	answers := make(chan url.Values, 1)
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := r.URL.Query()
		// Anything can call this address, only the service knows the state.
		if r.URL.Path != "/auth/callback" || answer.Get("state") != state {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Referrer-Policy", "no-referrer")
		io.WriteString(w, `<!doctype html><title>OpenCourseAuthor</title><body style="font:18px system-ui;margin:3em">&#10003; OpenCourseAuthor`)
		select {
		case answers <- answer:
		default:
		}
	})}
	go server.Serve(listener)
	defer func() {
		stop, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		server.Shutdown(stop) // lets the page above arrive
	}()
	s.Open(s.issuer() + "/api/accounts/authorize?" + query.Encode())

	var answer url.Values
	select {
	case answer = <-answers:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if answer.Get("error") != "" || answer.Get("code") == "" {
		return nil, fmt.Errorf("%w: %s", ErrBadKey, answer.Get("error"))
	}
	issued := answer.Get("client_id")
	switch {
	case account.ClientID == "" && (issued == "" || issued == chatGPTNewID):
		return nil, fmt.Errorf("%w: no client id", ErrFailed)
	case account.ClientID != "" && issued != "" && issued != account.ClientID:
		return nil, fmt.Errorf("%w: another client id", ErrFailed)
	case account.ClientID == "":
		account.ClientID = issued
	}
	got, err := s.request(ctx, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {account.ClientID}, "code": {answer.Get("code")},
		"code_verifier": {verifier}, "redirect_uri": {redirect}, "resource": {openAIAddress},
	})
	if err != nil {
		return nil, err
	}
	if err := s.checkID(ctx, got.ID, account.ClientID, nonce); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadKey, err)
	}
	if !slices.Contains(strings.Fields(got.Scope), chatGPTUse) {
		return nil, fmt.Errorf("%w: use of the plan was not allowed", ErrBadKey)
	}
	account.take(got)
	return account, nil
}

func (a *Account) take(t *tokens) {
	a.AccessToken = t.Access
	if t.Refresh != "" {
		a.RefreshToken = t.Refresh
	}
	a.Expires = time.Now().Add(time.Duration(t.ExpiresIn) * time.Second)
}

func (s SignIn) request(ctx context.Context, form url.Values) (*tokens, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.issuer()+"/api/accounts/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, errors.Join(ErrOffline, err)
	}
	defer response.Body.Close()
	if response.StatusCode >= 500 || response.StatusCode == 429 {
		return nil, fmt.Errorf("%w: status %d", ErrOffline, response.StatusCode)
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", ErrBadKey, response.StatusCode)
	}
	got := &tokens{}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(got); err != nil || got.Access == "" {
		return nil, fmt.Errorf("%w: unusable tokens", ErrFailed)
	}
	return got, nil
}

func (s SignIn) get(ctx context.Context, path string, value any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.issuer()+path, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	return json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(value)
}

// checkID checks that the ID token was made by the service for this sign-in.
func (s SignIn) checkID(ctx context.Context, token, clientID, nonce string) error {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return errors.New("no ID token")
	}
	var header struct{ Alg, Kid string }
	var claims struct {
		Iss, Sub, Nonce string
		Aud             audience
		Exp             int64
	}
	for i, value := range []any{&header, &claims} {
		raw, err := base64.RawURLEncoding.DecodeString(parts[i])
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, value); err != nil {
			return err
		}
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return err
	}
	if header.Alg != "RS256" {
		return fmt.Errorf("signature of kind %q", header.Alg)
	}
	var set struct {
		Keys []struct{ Kid, Kty, N, E string }
	}
	if err := s.get(ctx, "/.well-known/jwks.json", &set); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	valid := false
	for _, key := range set.Keys {
		n, errN := base64.RawURLEncoding.DecodeString(key.N)
		e, errE := base64.RawURLEncoding.DecodeString(key.E)
		if key.Kid != header.Kid || key.Kty != "RSA" || errN != nil || errE != nil || len(e) > 4 {
			continue
		}
		public := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		valid = valid || rsa.VerifyPKCS1v15(public, crypto.SHA256, sum[:], signature) == nil
	}
	switch {
	case !valid:
		return errors.New("wrong signature")
	case claims.Iss != s.issuer(), !slices.Contains(claims.Aud, clientID), claims.Nonce != nonce, claims.Sub == "":
		return errors.New("the ID token is for something else")
	case time.Now().After(time.Unix(claims.Exp, 0).Add(time.Minute)):
		return errors.New("the ID token is too old")
	}
	return nil
}

// audience is one text or a list.
type audience []string

func (a *audience) UnmarshalJSON(raw []byte) error {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		*a = audience{one}
		return nil
	}
	return json.Unmarshal(raw, (*[]string)(a))
}

// End tells the service that the sign-in is over.
func (s SignIn) End(ctx context.Context, account *Account) error {
	form := url.Values{"token": {account.RefreshToken}, "token_type_hint": {"refresh_token"}, "client_id": {account.ClientID}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.issuer()+"/api/accounts/oauth/revoke", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", response.StatusCode)
	}
	return nil
}

// NewChatGPT uses the plan of the user. save keeps renewed tokens; the old
// ones do not work any more then.
func NewChatGPT(signIn SignIn, account Account, save func(Account) error) Client {
	var mu sync.Mutex
	return &openAI{address: openAIAddress, plan: true, token: func(ctx context.Context) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if time.Until(account.Expires) > 2*time.Minute {
			return account.AccessToken, nil
		}
		got, err := signIn.request(ctx, url.Values{
			"grant_type": {"refresh_token"}, "client_id": {account.ClientID},
			"refresh_token": {account.RefreshToken}, "resource": {openAIAddress},
		})
		if err != nil {
			return "", err
		}
		account.take(got)
		return account.AccessToken, save(account)
	}}
}

func newUUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
