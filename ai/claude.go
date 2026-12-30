package ai

import (
	"context"
	"errors"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const claudeModel = "claude-opus-5-6"

type claude struct{ client anthropic.Client }

// NewClaude uses an API key from the Claude Console. Anthropic does not allow
// other programs to sign in with a Claude plan.
func NewClaude(key string, options ...option.RequestOption) Client {
	// Variables on the computer must not send texts to another place.
	fixed := []option.RequestOption{option.WithoutEnvironmentDefaults(), option.WithAPIKey(key)}
	return &claude{anthropic.NewClient(append(fixed, options...)...)}
}

func (c *claude) Check(ctx context.Context) error {
	_, err := c.client.Models.Get(ctx, claudeModel, anthropic.ModelGetParams{})
	return claudeError(err)
}

func (c *claude) Complete(ctx context.Context, instructions, input string, schema map[string]any) (string, error) {
	stream := c.client.Beta.Messages.NewStreaming(ctx, anthropic.BetaMessageNewParams{
		Model:     claudeModel,
		MaxTokens: 64000,
		System:    []anthropic.BetaTextBlockParam{{Text: instructions}},
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(input))},
		OutputConfig: anthropic.BetaOutputConfigParam{
			Effort: anthropic.BetaOutputConfigEffortMedium,
			Format: anthropic.BetaJSONOutputFormatParam{Schema: schema},
		},
		// Another Claude model answers if this one declines by mistake.
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	})
	defer stream.Close()
	var answer anthropic.BetaMessage
	for stream.Next() {
		if err := answer.Accumulate(stream.Current()); err != nil {
			return "", errors.Join(ErrFailed, err)
		}
	}
	if err := stream.Err(); err != nil {
		return "", claudeError(err)
	}
	switch answer.StopReason {
	case anthropic.BetaStopReasonEndTurn:
	case anthropic.BetaStopReasonRefusal:
		return "", ErrRefused
	default:
		return "", ErrFailed
	}
	var text strings.Builder
	for _, block := range answer.Content {
		if b, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			text.WriteString(b.Text)
		}
	}
	return text.String(), nil
}

func claudeError(err error) error {
	var api *anthropic.Error
	switch {
	case err == nil:
		return nil
	case !errors.As(err, &api):
		return errors.Join(ErrOffline, err)
	case strings.Contains(api.RawJSON(), "credit balance"):
		return ErrLimit
	}
	return statusError(api.StatusCode)
}

func statusError(status int) error {
	switch {
	case status == 401 || status == 403:
		return ErrBadKey
	case status == 402 || status == 429:
		return ErrLimit
	case status >= 500:
		return ErrOffline
	}
	return ErrFailed
}
