package sessionmanager

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	smclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
)

// ModelFacts are what the gateway's catalog says about a run's model.
type ModelFacts = smclient.ModelFacts

const (
	// evoContextWindow is the context size, in tokens, Evo is told for a model
	// whose own is not known. It is a cautious one: a model with more compacts
	// earlier than it has to.
	evoContextWindow = 128_000
	// evoMaxTokens is the output limit Evo is told for a Claude model whose own is
	// not known, since the Messages API needs one. Every Claude model since
	// version 4 takes it. With the other APIs Evo then sends none, and the provider's holds.
	evoMaxTokens = 32_000
)

// The APIs of Evo's models.json, and the gateway's names of them.
const (
	evoAPIMessages  = "anthropic-messages"
	evoAPIResponses = "openai-responses"
	evoAPIChat      = "openai-completions"

	dialectMessages  = "anthropic"
	dialectResponses = "responses"
	dialectChat      = "openai"
)

// The names of the vendors' own models, as the family or in the name of a gateway model.
var (
	claudeName = regexp.MustCompile(`(^anthropic/|claude)`)
	openAIName = regexp.MustCompile(`(^openai/|/(gpt-|o[1-9]|codex))`)
)

// evoAPI is the API Evo calls the model with: its vendor's own when the gateway
// serves the model with it, since only that one keeps Claude's prompt caching and
// signed reasoning, and the encrypted reasoning of OpenAI's models. Every other
// model takes chat completions. The gateway also names an API it translates, so
// that a model has one does not say that its vendor speaks it.
func evoAPI(model string, facts *ModelFacts) string {
	if facts == nil || len(facts.Dialects) == 0 {
		return evoAPIChat
	}
	has := func(d string) bool { return slices.Contains(facts.Dialects, d) }
	name := strings.ToLower(model)
	switch {
	// A cloud serves Claude's models with these two, whatever the gateway calls them.
	case has(dialectMessages) && (claudeName.MatchString(name) || !has(dialectResponses)):
		return evoAPIMessages
	case has(dialectResponses) && (openAIName.MatchString(name) || !has(dialectChat)):
		return evoAPIResponses
	default:
		return evoAPIChat
	}
}

// evoThinking is the thinking level Evo is started with, empty for a model that
// takes none. An agent without an effort leaves the model's default. Evo has one
// of its own, medium, so a model that is known to reason is given its API's.
func evoThinking(c EvoRunnerConfig) string {
	if c.ReasoningEffort != "" || c.Facts == nil || len(c.Facts.ReasoningEfforts) == 0 {
		return c.ReasoningEffort
	}
	level := effort.Level("")
	switch evoAPI(c.Model, c.Facts) {
	case evoAPIMessages:
		level = effort.High
	case evoAPIResponses:
		level = effort.Medium
	}
	if !slices.Contains(c.Facts.ReasoningEfforts, string(level)) {
		return ""
	}
	return string(level)
}

// evoAnswerLimit is the output limit Evo is told, 0 for none. Evo cuts it to what
// the conversation leaves of the context for the Messages API only. With the
// others it asks for all of it each time, and a provider refuses a prompt and an
// answer that do not fit together. So a limit of most of the context, which many
// models have, is left out there.
func evoAnswerLimit(facts ModelFacts, api string) int64 {
	switch {
	case api != evoAPIMessages && facts.ContextWindow > 0 && facts.MaxOutputTokens > facts.ContextWindow/2:
		return 0
	case facts.MaxOutputTokens > 0:
		return facts.MaxOutputTokens
	case api == evoAPIMessages:
		return evoMaxTokens
	}
	return 0
}

// evoModel is the run's model in models.json.
func evoModel(c EvoRunnerConfig, api string) map[string]any {
	facts := ModelFacts{}
	if c.Facts != nil {
		facts = *c.Facts
	}
	model := map[string]any{"id": c.Model, "contextWindow": evoContextWindow}
	if facts.ContextWindow > 0 {
		model["contextWindow"] = facts.ContextWindow
	}
	if limit := evoAnswerLimit(facts, api); limit > 0 {
		model["maxTokens"] = limit
	}
	// A model without this input refuses a picture, so an unknown one gets none.
	if slices.Contains(facts.InputModalities, "image") {
		model["input"] = []string{"text", "image"}
	}
	// Evo gives a model its reasoning back only when it is told to, and then on
	// every turn. The gateway passes it on to the providers that take it.
	if api == evoAPIChat && facts.WantsReasoning {
		model["compat"] = map[string]any{"requiresReasoningContent": true}
	}
	level := evoThinking(c)
	if level == "" {
		return model
	}
	model["reasoning"] = true
	// Evo lowers a level to one the model has, and hides xhigh and max unless they are named here.
	levels := map[string]any{level: level}
	if len(facts.ReasoningEfforts) > 0 {
		levels = map[string]any{"minimal": nil}
		for _, l := range effort.Levels() {
			levels[string(l)] = nil
			if slices.Contains(facts.ReasoningEfforts, string(l)) {
				levels[string(l)] = string(l)
			}
		}
	}
	model["thinkingLevelMap"] = levels
	// The Claude models with the level max think adaptively and take no budget of tokens.
	if api == evoAPIMessages && slices.Contains(facts.ReasoningEfforts, string(effort.Max)) {
		model["compat"] = map[string]any{"forceAdaptiveThinking": true}
	}
	return model
}

// evoModels is models.json: the inference gateway as the only provider, with the run's model.
func evoModels(c EvoRunnerConfig) map[string]any {
	api := evoAPI(c.Model, c.Facts)
	base := fmt.Sprintf("%s/run/%s", strings.TrimRight(c.InferenceGatewayURL, "/"), c.RunID)
	// Evo adds /v1/messages itself.
	if api != evoAPIMessages {
		base += "/v1"
	}
	return map[string]any{"providers": map[string]any{evoProvider: map[string]any{
		"name":    c.Brand.ProductName(),
		"baseUrl": base,
		"api":     api,
		// Placeholder: the enforcement proxy replaces the Authorization header.
		"apiKey": "keelgate-managed",
		"models": []any{evoModel(c, api)},
	}}}
}
