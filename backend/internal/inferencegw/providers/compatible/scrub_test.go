package compatible

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	openai "github.com/openai/openai-go/v3"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const scrubKey = "sk-ant-api03-Hf7Qz2Lm9Xc4Vb6N"

// leaked reports the first six characters of the key's secret portion that
// text holds, "" for none.
func leaked(text string) string {
	secret := strings.TrimPrefix(scrubKey, "sk-ant-api03-")
	for i := 0; i+fragment <= len(secret); i++ {
		if strings.Contains(text, secret[i:i+fragment]) {
			return secret[i : i+fragment]
		}
	}
	return ""
}

// echoing answers every call with an error that repeats the key.
func echoing(t *testing.T, status int, stream bool) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		body := `{"type":"error","error":{"type":"invalid_request_error","message":"Incorrect API key provided: ` + scrubKey[:8] + "****" + scrubKey[len(scrubKey)-8:] + `, ` + scrubKey + `"}}`
		if stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "event: error\ndata: "+body+"\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Should-Retry", "false")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return server.URL + "/v1"
}

func TestNoErrorCarriesTheKeyBack(t *testing.T) {
	openaiParams := openai.ChatCompletionNewParams{Model: "m", Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")}}
	anthropicParams := anthropic.MessageNewParams{Model: "claude-x", MaxTokens: 16, Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("hi"))}}
	for name, tc := range map[string]struct {
		status int
		stream bool
	}{"401": {status: 401}, "403": {status: 403}, "400": {status: 400}, "500": {status: 500}, "stream error event": {status: 200, stream: true}} {
		for _, api := range []ip.API{ip.APIChatCompletions, ip.APIMessages} {
			var log strings.Builder
			c, err := New(Config{BaseURL: echoing(t, tc.status, tc.stream), APIs: []ip.API{api}, APIKey: scrubKey, HideErrorBodies: true},
				"compatible:e", logging.NewLoggerWithOutput(&log))
			if err != nil {
				t.Fatal(err)
			}
			var failures []error
			if api == ip.APIMessages {
				_, err = c.AnthropicMessages(t.Context(), anthropicParams)
				failures = append(failures, err)
				events, streamErr := c.AnthropicMessagesStream(t.Context(), anthropicParams)
				failures = append(failures, streamErr)
				for e := range events {
					failures = append(failures, e.Err)
				}
			} else {
				if !tc.stream {
					_, err = c.ChatCompletion(t.Context(), openaiParams)
					failures = append(failures, err)
				}
				chunks, streamErr := c.ChatCompletionStream(t.Context(), openaiParams)
				failures = append(failures, streamErr)
				for chunk := range chunks {
					failures = append(failures, chunk.Err)
				}
			}
			_, listErr := c.ListModels(t.Context())
			failures = append(failures, listErr)
			failed := false
			for _, err := range failures {
				if err == nil {
					continue
				}
				failed = true
				text := err.Error()
				var ce *inferencegw.ConnectorError
				if errors.As(err, &ce) {
					text += ce.ProviderMessage
				}
				if part := leaked(text); part != "" {
					t.Errorf("%s %s: an error holds %q: %s", name, api, part, text)
				}
				if ce != nil && (tc.status == 401 || tc.status == 403) && ce.ProviderMessage != "the provider refused the gateway's credential" {
					t.Errorf("%s %s: message = %q", name, api, ce.ProviderMessage)
				}
			}
			if !failed {
				t.Errorf("%s %s: no call failed", name, api)
			}
			if part := leaked(log.String()); part != "" {
				t.Errorf("%s %s: the log holds %q: %s", name, api, part, log.String())
			}
		}
	}
}

func TestScrubberKeepsOtherErrors(t *testing.T) {
	const message = `{"error":{"message":"prompt is too long"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, message)
	}))
	defer server.Close()
	for _, key := range []string{scrubKey, "", "abc"} {
		client := &http.Client{Transport: Scrubbed(http.DefaultTransport, key)}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if string(body) != message {
			t.Errorf("key %q: body = %s", key, body)
		}
	}
}
