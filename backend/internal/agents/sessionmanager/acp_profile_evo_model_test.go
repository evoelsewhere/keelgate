package sessionmanager

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
)

// Evo knows one provider, the gateway, with the run's model and a placeholder
// key. What the catalog says of the model decides the API and its limits.
func TestEvoProfile_Models(t *testing.T) {
	three, five := []string{"low", "medium", "high"}, []string{"low", "medium", "high", "xhigh", "max"}
	const threeLevels = `"reasoning":true,"thinkingLevelMap":{"high":"high","low":"low","max":null,"medium":"medium","minimal":null,"xhigh":null}`
	for _, tc := range []struct {
		name, model, effort string
		facts               *ModelFacts
		api, path           string
		wantModel           string
		thinking            string
	}{
		{name: "nothing known", model: "anthropic/claude-sonnet-5", api: evoAPIChat, path: "/v1",
			wantModel: `{"contextWindow":128000,"id":"anthropic/claude-sonnet-5"}`},
		{name: "nothing known but the effort", model: "m/x", effort: "max", api: evoAPIChat, path: "/v1", thinking: "max",
			wantModel: `{"contextWindow":128000,"id":"m/x","reasoning":true,"thinkingLevelMap":{"max":"max"}}`},
		{name: "Claude", model: "anthropic/claude-sonnet-5", effort: "xhigh", api: evoAPIMessages, thinking: "xhigh",
			facts: &ModelFacts{ContextWindow: 1000000, MaxOutputTokens: 64000, InputModalities: []string{"text", "image"},
				Dialects: []string{"anthropic", "openai", "responses"}, ReasoningEfforts: five},
			wantModel: `{"compat":{"forceAdaptiveThinking":true},"contextWindow":1000000,"id":"anthropic/claude-sonnet-5","input":["text","image"],"maxTokens":64000,` +
				`"reasoning":true,"thinkingLevelMap":{"high":"high","low":"low","max":"max","medium":"medium","minimal":null,"xhigh":"xhigh"}}`},
		{name: "Claude of a cloud under another name, limits and effort not known", model: "team/smart", api: evoAPIMessages, thinking: "high",
			facts:     &ModelFacts{Dialects: []string{"openai", "anthropic"}, ReasoningEfforts: three},
			wantModel: `{"contextWindow":128000,"id":"team/smart","maxTokens":32000,` + threeLevels + `}`},
		{name: "Claude that takes no effort", model: "anthropic/claude-haiku-4-5", api: evoAPIMessages,
			facts:     &ModelFacts{Dialects: []string{"anthropic", "openai", "responses"}},
			wantModel: `{"contextWindow":128000,"id":"anthropic/claude-haiku-4-5","maxTokens":32000}`},
		{name: "OpenAI", model: "openai/gpt-6", api: evoAPIResponses, path: "/v1", thinking: "medium",
			facts:     &ModelFacts{ContextWindow: 400000, Dialects: []string{"openai", "responses"}, ReasoningEfforts: three},
			wantModel: `{"contextWindow":400000,"id":"openai/gpt-6",` + threeLevels + `}`},
		{name: "another vendor, whose responses the gateway translates", model: "deepseek/deepseek-v4", api: evoAPIChat, path: "/v1",
			facts:     &ModelFacts{Dialects: []string{"openai", "responses"}, ReasoningEfforts: three},
			wantModel: `{"contextWindow":128000,"id":"deepseek/deepseek-v4"}`},
		{name: "a vendor that wants its reasoning back", model: "xiaomi/mimo-v2-6-pro", api: evoAPIChat, path: "/v1",
			facts:     &ModelFacts{ContextWindow: 1048576, MaxOutputTokens: 131072, Dialects: []string{"openai", "responses"}, WantsReasoning: true},
			wantModel: `{"compat":{"requiresReasoningContent":true},"contextWindow":1048576,"id":"xiaomi/mimo-v2-6-pro","maxTokens":131072}`},
		{name: "an answer as long as the context", model: "kimi/kimi-k3", api: evoAPIChat, path: "/v1",
			facts:     &ModelFacts{ContextWindow: 262144, MaxOutputTokens: 262144, Dialects: []string{"openai", "responses"}},
			wantModel: `{"contextWindow":262144,"id":"kimi/kimi-k3"}`},
		{name: "an answer as long as the context, which Evo cuts for Messages", model: "minimax/m3", api: evoAPIMessages,
			facts:     &ModelFacts{ContextWindow: 200000, MaxOutputTokens: 200000, Dialects: []string{"anthropic"}},
			wantModel: `{"contextWindow":200000,"id":"minimax/m3","maxTokens":200000}`},
		{name: "responses only", model: "acme/x", api: evoAPIResponses, path: "/v1", facts: &ModelFacts{Dialects: []string{"responses"}},
			wantModel: `{"contextWindow":128000,"id":"acme/x"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testEvoProfile()
			p.cfg.Model, p.cfg.ReasoningEffort, p.cfg.Facts, p.cfg.Brand = tc.model, tc.effort, tc.facts, brand.MustNew("Example")
			workDir := t.TempDir()
			if _, err := p.Prepare(workDir); err != nil {
				t.Fatalf("Prepare: %v", err)
			}
			want := `{"providers":{"keelgate":{"api":"` + tc.api + `","apiKey":"keelgate-managed",` +
				`"baseUrl":"http://inference-gateway.test/run/run-1` + tc.path + `","models":[` + tc.wantModel + `],"name":"Example"}}}`
			if got := readFile(t, filepath.Join(evoDir(workDir), "models.json")); got != want {
				t.Errorf("models.json = %s\nwant %s", got, want)
			}
			_, args := p.Command(workDir)
			level := ""
			if i := slices.Index(args, "--thinking"); i >= 0 {
				level = args[i+1]
			}
			if level != tc.thinking {
				t.Errorf("--thinking = %q, want %q", level, tc.thinking)
			}
		})
	}
}
