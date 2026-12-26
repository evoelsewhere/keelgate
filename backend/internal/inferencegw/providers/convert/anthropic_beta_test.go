package convert

import (
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"
)

func TestAnthropicBetaOptions(t *testing.T) {
	t.Parallel()
	for thinking, want := range map[string]int{
		`{"type":"adaptive","display":"updates"}`:    1,
		`{"type":"adaptive","display":"summarized"}`: 0,
		`{"type":"adaptive"}`:                        0,
		`{"type":"disabled"}`:                        0,
		`null`:                                       0,
	} {
		var params anthropic.MessageNewParams
		if err := params.UnmarshalJSON([]byte(`{"model":"claude-sonnet-5-6","max_tokens":10,"thinking":` + thinking + `,"messages":[]}`)); err != nil {
			t.Fatal(err)
		}
		if got := len(AnthropicBetaOptions(&params)); got != want {
			t.Errorf("thinking %s: %d options, want %d", thinking, got, want)
		}
	}
}
