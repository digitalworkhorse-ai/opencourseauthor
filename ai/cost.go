package ai

// Prices in US dollars for a million tokens, as of December 2026:
// https://platform.claude.com/docs/en/about-claude/pricing and
// https://developers.openai.com/api/docs/pricing
var prices = map[string]struct{ in, out float64 }{
	Claude: {4, 20}, // claudeModel
	OpenAI: {2, 10}, // openAIModel
}

const (
	lettersPerToken = 3.0   // German has longer words than English, better a little too much
	answerTokens    = 5000. // of a usual exercise, with thinking
)

// Cost estimates what requests with so many letters cost in US dollars. It is
// 0 if the user pays with a plan.
func Cost(provider string, letters, requests int) float64 {
	p := prices[provider]
	return (float64(letters)/lettersPerToken*p.in + float64(requests)*answerTokens*p.out) / 1e6
}
