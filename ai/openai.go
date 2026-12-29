package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	openAIAddress = "https://api.openai.com/v1"
	openAIModel   = "gpt-6.2-sol" // for API keys
)

type openAI struct {
	address string
	model   string // empty: the first one the account offers
	token   func(ctx context.Context) (string, error)
	plan    bool // the plan of the user pays, which allows fewer options
}

// NewOpenAI uses an API key from the OpenAI platform.
func NewOpenAI(key string) Client {
	return &openAI{address: openAIAddress, model: openAIModel, token: func(context.Context) (string, error) { return key, nil }}
}

func (o *openAI) send(ctx context.Context, method, path string, body any) (*http.Response, error) {
	token, err := o.token(ctx)
	if err != nil {
		return nil, err
	}
	var content io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		content = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, o.address+path, content)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, errors.Join(ErrOffline, err)
	}
	if response.StatusCode != http.StatusOK {
		defer response.Body.Close()
		var failure struct {
			Error struct{ Code, Message string }
		}
		raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<16))
		json.Unmarshal(raw, &failure)
		return nil, openAIError(failure.Error.Code, response.StatusCode)
	}
	return response, nil
}

func openAIError(code string, status int) error {
	base := statusError(status)
	switch code {
	case "subscription_sharing_usage_limit_exceeded", "insufficient_quota", "rate_limit_exceeded":
		base = ErrLimit
	case "subscription_sharing_usage_unavailable", "subscription_sharing_user_unavailable", "server_error":
		base = ErrOffline
	case "content_policy_violation", "invalid_prompt":
		base = ErrRefused
	}
	return fmt.Errorf("%w: status %d %s", base, status, code)
}

func (o *openAI) Check(ctx context.Context) error {
	response, err := o.send(ctx, http.MethodGet, "/models", nil)
	if err == nil {
		response.Body.Close()
	}
	return err
}

// firstModel returns the model that the account offers first.
func (o *openAI) firstModel(ctx context.Context) (string, error) {
	response, err := o.send(ctx, http.MethodGet, "/models", nil)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	var list struct {
		Models []struct{ Slug, Visibility string }
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<22)).Decode(&list); err != nil {
		return "", fmt.Errorf("%w: %v", ErrFailed, err)
	}
	for _, model := range list.Models {
		if model.Visibility == "list" {
			return model.Slug, nil
		}
	}
	return "", fmt.Errorf("%w: no model", ErrFailed)
}

func (o *openAI) Complete(ctx context.Context, instructions, input string, schema map[string]any) (string, error) {
	model := o.model
	if model == "" {
		var err error
		if model, err = o.firstModel(ctx); err != nil {
			return "", err
		}
	}
	body := map[string]any{
		"model": model, "instructions": instructions, "store": false, "stream": true,
		"input": []any{map[string]any{"role": "user", "content": input}},
	}
	if !o.plan { // not documented for plans; there the instructions describe the JSON
		body["text"] = map[string]any{"format": map[string]any{"type": "json_schema", "name": "draft", "strict": true, "schema": schema}}
	}
	response, err := o.send(ctx, http.MethodPost, "/responses", body)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()

	var text strings.Builder
	lines := bufio.NewScanner(io.LimitReader(response.Body, 1<<25))
	lines.Buffer(nil, 1<<24)
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data:")
		if !ok {
			continue
		}
		var event struct {
			Type, Delta, Code string
			Response          struct {
				Error struct{ Code string }
			}
		}
		if json.Unmarshal([]byte(data), &event) != nil {
			continue // such as [DONE]
		}
		switch event.Type {
		case "response.output_text.delta":
			text.WriteString(event.Delta)
		case "response.refusal.delta":
			return "", ErrRefused
		case "response.completed":
			return text.String(), nil
		case "response.failed":
			return "", openAIError(event.Response.Error.Code, 0)
		case "error":
			return "", openAIError(event.Code, 0)
		case "response.incomplete":
			return "", ErrFailed
		}
	}
	if err := lines.Err(); err != nil {
		return "", errors.Join(ErrOffline, err)
	}
	return "", fmt.Errorf("%w: the answer broke off", ErrFailed)
}
