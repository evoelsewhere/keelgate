package gemini

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

type fake struct {
	status  int
	answers []string
	urls    []string
	header  http.Header
	body    map[string]any
}

func (f *fake) RoundTrip(r *http.Request) (*http.Response, error) {
	f.urls, f.header = append(f.urls, r.Method+" "+r.URL.String()), r.Header.Clone()
	if r.Body != nil {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &f.body)
	}
	body := f.answers[min(len(f.urls), len(f.answers))-1]
	return &http.Response{StatusCode: f.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func clientOf(f *fake) openai.Client {
	return openai.NewClient(option.WithBaseURL("https://g.test/v1beta"), option.WithAPIKey("k-made-up"), option.WithMaxRetries(0),
		option.WithHTTPClient(&http.Client{Transport: Transport(f, "k-made-up")}))
}

func paramsOf(t *testing.T, body string) openai.ChatCompletionNewParams {
	t.Helper()
	var p openai.ChatCompletionNewParams
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRequest(t *testing.T) {
	f := &fake{status: 200, answers: []string{`{"candidates":[{"content":{"parts":[{"text":"pong"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1,"thoughtsTokenCount":4,"cachedContentTokenCount":2}}`}}
	client := clientOf(f)
	got, err := client.Chat.Completions.New(t.Context(), paramsOf(t, `{"model":"gemini-3-pro","max_completion_tokens":9,"reasoning_effort":"medium","tool_choice":"required",
		"messages":[{"role":"system","content":"be brief"},
			{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]},
			{"role":"assistant","content":null,"tool_calls":[{"id":"abc~ts~SIG==","type":"function","function":{"name":"read","arguments":"{\"p\":1}"}},{"id":"call_gw_1","type":"function","function":{"name":"ls","arguments":""}}]},
			{"role":"tool","tool_call_id":"abc~ts~SIG==","content":"one"},{"role":"tool","tool_call_id":"call_gw_1","content":"two"}],
		"tools":[{"type":"function","function":{"name":"read","description":"d","parameters":{"type":"object","$defs":{"P":{"type":["string","null"]}},"additionalProperties":false,"properties":{"p":{"$ref":"#/$defs/P"},"const":{"const":"x"}}}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Choices[0].Message.Content != "pong" || got.Choices[0].FinishReason != "stop" ||
		got.Usage.PromptTokens != 3 || got.Usage.CompletionTokens != 5 || got.Usage.PromptTokensDetails.CachedTokens != 2 {
		t.Errorf("answer = %s", got.RawJSON())
	}
	if f.urls[0] != "POST https://g.test/v1beta/models/gemini-3-pro:generateContent" || f.header.Get(keyHeader) != "k-made-up" || f.header.Get("Authorization") != "" {
		t.Errorf("called %s with %v", f.urls[0], f.header)
	}
	want := `{"contents":[{"parts":[{"text":"look"},{"inlineData":{"data":"AAAA","mimeType":"image/png"}}],"role":"user"},` +
		`{"parts":[{"functionCall":{"args":{"p":1},"id":"abc","name":"read"},"thoughtSignature":"SIG=="},{"functionCall":{"args":{},"name":"ls"}}],"role":"model"},` +
		`{"parts":[{"functionResponse":{"id":"abc","name":"read","response":{"output":"one"}}},{"functionResponse":{"name":"ls","response":{"output":"two"}}}],"role":"user"}],` +
		`"generationConfig":{"maxOutputTokens":9,"thinkingConfig":{"includeThoughts":true,"thinkingLevel":"high"}},` +
		`"systemInstruction":{"parts":[{"text":"be brief"}]},"toolConfig":{"functionCallingConfig":{"mode":"ANY"}},` +
		`"tools":[{"functionDeclarations":[{"description":"d","name":"read","parameters":{"properties":{"const":{"enum":["x"],"type":"string"},"p":{"nullable":true,"type":"string"}},"type":"object"}}]}]}`
	if body := asJSON(t, f.body); body != want {
		t.Errorf("sent\n%s\nwant\n%s", body, want)
	}
}

func TestStream(t *testing.T) {
	f := &fake{status: 200, answers: []string{
		`data: {"candidates":[{"content":{"parts":[{"text":"hmm","thought":true}]}}]}` + "\r\n\r\n" +
			`data: {"candidates":[{"content":{"parts":[{"functionCall":{"name":"read","args":{"p":"a"}},"thoughtSignature":"S1"},{"functionCall":{"name":"read","args":{"p":"b"}}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1}}` + "\r\n\r\n"}}
	client := clientOf(f)
	stream := client.Chat.Completions.NewStreaming(t.Context(), paramsOf(t, `{"model":"gemini-2.5-flash","messages":[{"role":"user","content":"x"}],"reasoning_effort":"low"}`))
	acc := openai.ChatCompletionAccumulator{}
	thought := ""
	for stream.Next() {
		chunk := stream.Current()
		acc.AddChunk(chunk)
		if len(chunk.Choices) > 0 {
			thought += chunk.Choices[0].Delta.JSON.ExtraFields["reasoning_content"].Raw()
		}
	}
	if err := stream.Err(); err != nil {
		t.Fatal(err)
	}
	calls := acc.Choices[0].Message.ToolCalls
	if len(calls) != 2 || !strings.HasSuffix(calls[0].ID, signatureMark+"S1") || strings.Contains(calls[1].ID, signatureMark) ||
		calls[1].Function.Arguments != `{"p":"b"}` || acc.Choices[0].FinishReason != "tool_calls" || acc.Usage.TotalTokens != 4 || thought != `"hmm"` {
		t.Errorf("answer = %+v, thought %s", acc.ChatCompletion, thought)
	}
	if f.urls[0] != "POST https://g.test/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse" {
		t.Errorf("called %s", f.urls[0])
	}
	if config := asJSON(t, f.body["generationConfig"]); config != `{"thinkingConfig":{"includeThoughts":true,"thinkingBudget":2048}}` {
		t.Errorf("config = %s", config)
	}
}

func TestStreamThatIsCutIsAnError(t *testing.T) {
	f := &fake{status: 200, answers: []string{`data: {"candidates":[{"content":{"parts":[{"text":"half"}]}}]}` + "\n\n"}}
	client := clientOf(f)
	stream := client.Chat.Completions.NewStreaming(t.Context(), paramsOf(t, `{"model":"gemini-2.5-pro","messages":[{"role":"user","content":"x"}]}`))
	for stream.Next() {
	}
	if stream.Err() == nil {
		t.Error("a cut stream ended well")
	}
}

func TestErrorsAndRefusals(t *testing.T) {
	client := clientOf(&fake{status: 429, answers: []string{`[{"error":{"code":429,"message":"slow down","status":"RESOURCE_EXHAUSTED"}}]`}})
	ask := func(client openai.Client, body string) string {
		_, err := client.Chat.Completions.New(t.Context(), paramsOf(t, body))
		if err == nil {
			t.Fatal("no error")
		}
		refusal, ok := errors.AsType[*openai.Error](err)
		if !ok {
			t.Fatalf("error = %v", err)
		}
		return strconv.Itoa(refusal.StatusCode) + " " + refusal.Message
	}
	if got := ask(client, `{"model":"gemini-3-pro","messages":[{"role":"user","content":"x"}]}`); !strings.Contains(got, "429") || !strings.Contains(got, "slow down") {
		t.Errorf("error = %s", got)
	}
	silent := &fake{status: 200, answers: []string{`{}`}}
	for name, body := range map[string]string{
		"a picture by address": `{"model":"gemini-3-pro","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"http://10.0.0.1/x.png"}}]}]}`,
		"a path as the model":  `{"model":"../../x","messages":[{"role":"user","content":"x"}]}`,
		"a query in the model": `{"model":"gemini?key=x","messages":[{"role":"user","content":"x"}]}`,
	} {
		if got := ask(clientOf(silent), body); !strings.Contains(got, "400") || len(silent.urls) != 0 {
			t.Errorf("%s: %s, %v", name, got, silent.urls)
		}
	}
}

// A call that another model made has no signature, and Gemini 3 wants one.
func TestUnsignedCall(t *testing.T) {
	names := map[string]string{}
	calls := []chatToolCall{{ID: "x", Function: chatFunctionCall{Name: "f"}}, {ID: "y", Function: chatFunctionCall{Name: "f"}}}
	parts, err := callParts(calls, names, true)
	if err != nil || parts[0].ThoughtSignature != unsigned || parts[1].ThoughtSignature != "" {
		t.Errorf("parts = %+v, %v", parts, err)
	}
	if parts, _ = callParts(calls, names, false); parts[0].ThoughtSignature != "" {
		t.Errorf("an older model got %q", parts[0].ThoughtSignature)
	}
}

func TestModels(t *testing.T) {
	f := &fake{status: 200, answers: []string{
		`{"models":[{"name":"models/gemini-3-pro","displayName":"Gemini 3 Pro","inputTokenLimit":1048576,"outputTokenLimit":65536,"supportedGenerationMethods":["generateContent"]},{"name":"models/embed","supportedGenerationMethods":["embedContent"]}],"nextPageToken":"n"}`,
		`{"models":[{"name":"models/gemini-2.5-flash","supportedGenerationMethods":["generateContent"]}]}`}}
	client := clientOf(f)
	page, err := client.Models.List(t.Context())
	if err != nil || len(page.Data) != 2 || page.Data[0].ID != "gemini-3-pro" || page.Data[1].ID != "gemini-2.5-flash" {
		t.Fatalf("models = %+v, %v", page, err)
	}
	none := &fake{status: 200, answers: []string{`{}`}}
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://us-central1-aiplatform.googleapis.com/v1/publishers/google/models", nil)
	if resp, err := Transport(none, "k").RoundTrip(request); err != nil || resp.StatusCode != http.StatusNotFound || len(none.urls) != 0 {
		t.Errorf("Vertex AI was asked for its models: %v, %v", none.urls, err)
	}
	if f.urls[1] != "GET https://g.test/v1beta/models?pageSize=1000&pageToken=n" {
		t.Errorf("called %v", f.urls)
	}
}
