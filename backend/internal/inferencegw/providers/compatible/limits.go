package compatible

import (
	"encoding/json"
	"slices"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
)

// maxLimit is the largest limit that is believed.
const maxLimit = 100_000_000

// listedLimits are the names endpoints give the limits of a model in their
// lists: OpenRouter and Together, Groq, vLLM, Mistral, Anthropic and the
// gateway's own list for Gemini.
type listedLimits struct {
	ContextLength       json.Number `json:"context_length"`
	ContextWindow       json.Number `json:"context_window"`
	MaxModelLen         json.Number `json:"max_model_len"`
	MaxContextLength    json.Number `json:"max_context_length"`
	MaxInputTokens      json.Number `json:"max_input_tokens"`
	MaxOutputTokens     json.Number `json:"max_output_tokens"`
	MaxCompletionTokens json.Number `json:"max_completion_tokens"`
	MaxTokens           json.Number `json:"max_tokens"`
	TopProvider         struct {
		MaxCompletionTokens json.Number `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Architecture struct {
		InputModalities []string `json:"input_modalities"`
	} `json:"architecture"`
}

// readLimits adds to m what its /models entry says of its limits and pictures.
func readLimits(m *inferencegw.ProviderModel, raw string) {
	var l listedLimits
	if json.Unmarshal([]byte(raw), &l) != nil {
		return
	}
	m.ContextWindow = firstLimit(l.ContextLength, l.ContextWindow, l.MaxModelLen, l.MaxContextLength, l.MaxInputTokens)
	m.MaxOutputTokens = firstLimit(l.TopProvider.MaxCompletionTokens, l.MaxOutputTokens, l.MaxCompletionTokens, l.MaxTokens)
	if slices.Contains(l.Architecture.InputModalities, "image") && !slices.Contains(m.InputModalities, inferencegw.ModalityImage) {
		m.InputModalities = append(slices.Clone(m.InputModalities), inferencegw.ModalityImage)
	}
}

func firstLimit(values ...json.Number) int64 {
	for _, v := range values {
		if n, err := v.Int64(); err == nil && n > 0 && n <= maxLimit {
			return n
		}
	}
	return 0
}
