package compatible

import (
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
)

func TestReadLimits(t *testing.T) {
	for raw, want := range map[string][3]int64{
		`{"id":"or","context_length":200000,"top_provider":{"max_completion_tokens":64000},"architecture":{"input_modalities":["text","image"]}}`: {200000, 64000, 1},
		`{"id":"groq","context_window":131072,"max_completion_tokens":32768}`:                                                                     {131072, 32768, 0},
		`{"id":"vllm","max_model_len":32768}`:                             {32768, 0, 0},
		`{"id":"claude","max_input_tokens":1000000,"max_tokens":128000}`:  {1000000, 128000, 0},
		`{"id":"odd","context_length":-1,"max_output_tokens":9999999999}`: {0, 0, 0},
		`{"id":"null","context_length":null}`:                             {0, 0, 0},
		`{"id":"text","context_length":"a lot"}`:                          {0, 0, 0},
	} {
		m := inferencegw.ProviderModel{InputModalities: []inferencegw.Modality{inferencegw.ModalityText}}
		readLimits(&m, raw)
		if got := [3]int64{m.ContextWindow, m.MaxOutputTokens, int64(len(m.InputModalities) - 1)}; got != want {
			t.Errorf("%s = %v, want %v", raw, got, want)
		}
	}
}
