package convert_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/openai/openai-go/v3/responses"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/convert"
)

// Clients give the earlier answers of a conversation back with output_text parts.
func TestBridges_KeepTheTextOfEarlierAnswers(t *testing.T) {
	t.Parallel()
	var params responses.ResponseNewParams
	if err := json.Unmarshal([]byte(`{"model":"m","max_output_tokens":9,"input":[
		{"type":"message","role":"user","content":[{"type":"input_text","text":"first question"}]},
		{"type":"message","role":"assistant","content":[{"type":"output_text","text":"first answer"}]},
		{"type":"message","role":"user","content":[{"type":"input_text","text":"second question"}]}]}`), &params); err != nil {
		t.Fatal(err)
	}
	chat, err := convert.ResponsesParamsToChatCompletionParams(t.Context(), params)
	if err != nil {
		t.Fatal(err)
	}
	messages, err := convert.ResponsesParamsToAnthropicParams(t.Context(), params)
	if err != nil {
		t.Fatal(err)
	}
	for name, request := range map[string]any{"chat completions": chat, "messages": messages} {
		raw, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "first answer") {
			t.Errorf("%s: sent %s, without the earlier answer", name, raw)
		}
	}
}
