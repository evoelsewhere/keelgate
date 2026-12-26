package sessionmanager

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func TestSummarizer_CallsMessagesEndpointWithModel(t *testing.T) {
	var gotPath, gotModel, gotUserMsg string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		var req messagesRequest
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		gotModel = req.Model
		if len(req.Messages) > 0 {
			gotUserMsg = req.Messages[0].Content
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"content":[{"type":"text","text":"Summarize the auth refactor"}]}`)) //nolint:errcheck
	}))
	defer srv.Close()

	s := newSummarizer(logging.NewLogger())
	got, err := s.Summarize(context.Background(), srv.URL+"/run/run-1", "anthropic/claude-sonnet-4-6", "please refactor the auth module", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "Summarize the auth refactor" {
		t.Errorf("summary = %q, want %q", got, "Summarize the auth refactor")
	}
	if gotPath != "/run/run-1/v1/messages" {
		t.Errorf("path = %q, want /run/run-1/v1/messages", gotPath)
	}
	if gotModel != "anthropic/claude-sonnet-4-6" {
		t.Errorf("model = %q, want the session's model", gotModel)
	}
	if !strings.Contains(gotUserMsg, "please refactor the auth module") {
		t.Errorf("user message should embed the initial message as data to label, got %q", gotUserMsg)
	}
}

// Newer Anthropic models (claude-sonnet-5 on Bedrock) reject any request that
// sets temperature with a 400, so the summary request must not send it at all.
func TestSummarizer_OmitsTemperature(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"content":[{"type":"text","text":"Label"}]}`)) //nolint:errcheck
	}))
	defer srv.Close()

	s := newSummarizer(logging.NewLogger())
	if _, err := s.Summarize(context.Background(), srv.URL, "anthropic/claude-sonnet-5", "x", true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body == nil {
		t.Fatal("request body was not captured")
	}
	if _, ok := body["temperature"]; ok {
		t.Errorf("request sent temperature=%v; it must be omitted", body["temperature"])
	}
}

func TestSummarizer_TruncatesToMaxChars(t *testing.T) {
	long := strings.Repeat("a", 200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(messagesResponse{ //nolint:errcheck,errchkjson
			Content: []messagesContentBlock{{Type: "text", Text: long}},
		})
	}))
	defer srv.Close()

	s := newSummarizer(logging.NewLogger())
	got, err := s.Summarize(context.Background(), srv.URL, "m", "x", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if utf8.RuneCountInString(got) != summaryMaxChars {
		t.Errorf("len = %d runes, want %d", utf8.RuneCountInString(got), summaryMaxChars)
	}
}

func TestTruncateSummary_MultibyteUnicodeAtBoundary(t *testing.T) {
	// Fill to two runes short of the cap, then push past it with 4-byte emoji so
	// the cut lands mid-emoji if the logic were byte-based instead of rune-based.
	in := strings.Repeat("a", summaryMaxChars-2) + "🚀🔥🌟"
	got := truncateSummary(in)

	if !utf8.ValidString(got) {
		t.Fatalf("truncated string is not valid UTF-8: %q", got)
	}
	if n := utf8.RuneCountInString(got); n != summaryMaxChars {
		t.Errorf("rune count = %d, want %d", n, summaryMaxChars)
	}
	if !strings.HasSuffix(got, "🚀🔥") {
		t.Errorf("expected the cut to land on a rune boundary keeping 🚀🔥, got %q", got)
	}
}

func TestTruncateSummary_TrimsWhitespace(t *testing.T) {
	if got := truncateSummary("  \t Build the thing \n "); got != "Build the thing" {
		t.Errorf("truncateSummary = %q, want trimmed %q", got, "Build the thing")
	}
}

func TestSummarizer_ErrorOnNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"code":"policy_denied"}`)) //nolint:errcheck
	}))
	defer srv.Close()

	s := newSummarizer(logging.NewLogger())
	if _, err := s.Summarize(context.Background(), srv.URL, "m", "x", true); err == nil {
		t.Fatal("expected error for 403 response, got nil")
	}
}

func TestSummarizer_ErrorOnEmptyContentAndMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"content":[]}`)) //nolint:errcheck
	}))
	defer srv.Close()

	s := newSummarizer(logging.NewLogger())
	if _, err := s.Summarize(context.Background(), srv.URL, "m", "  \n", true); err == nil {
		t.Fatal("expected error for empty content and blank message, got nil")
	}
}

// A reasoning model returns a "thinking" block before the "text" block; the
// summary must come from the text block, not the thinking block.
func TestSummarizer_SkipsLeadingThinkingBlock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"content":[{"type":"thinking","thinking":"reasoning about the label..."},{"type":"text","text":"Audit the repo"}]}`)) //nolint:errcheck
	}))
	defer srv.Close()

	s := newSummarizer(logging.NewLogger())
	got, err := s.Summarize(context.Background(), srv.URL, "m", "x", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "Audit the repo" {
		t.Errorf("summary = %q, want %q", got, "Audit the repo")
	}
}

// A reasoning model can spend its whole token budget thinking and return only
// a thinking block; the label falls back to the first line of the message, not
// the thinking block's content.
func TestSummarizer_FallsBackOnThinkingBlockOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"stop_reason":"max_tokens","content":[{"type":"thinking","thinking":"reasoning..."}]}`)) //nolint:errcheck
	}))
	defer srv.Close()

	s := newSummarizer(logging.NewLogger())
	got, err := s.Summarize(context.Background(), srv.URL, "m", "\nSummarise https://github.com/evoelsewhere/keelgate/pull/768\nmore detail", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := "Summarise https://github.com/evoelsewhere/keelgate/pull/768"; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
}

// strictServer answers like the gateway in front of a model that takes no
// thinking setting but the default. It serves the model only on the API whose
// path ends in served, and records every path and body.
func strictServer(t *testing.T, served string, paths *[]string, bodies *[]map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		*paths, *bodies = append(*paths, r.URL.Path), append(*bodies, body)
		w.Header().Set("Content-Type", "application/json")
		messages := strings.HasSuffix(r.URL.Path, "/v1/messages")
		switch {
		case !strings.HasSuffix(r.URL.Path, served) && messages:
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"this model is not supported on this endpoint; use POST /v1/chat/completions for non-Anthropic models"}}`)) //nolint:errcheck
		case !strings.HasSuffix(r.URL.Path, served):
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"code":"model_not_supported","message":"this model is not supported on this endpoint"}`)) //nolint:errcheck
		case body["thinking"] != nil:
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"\"thinking.type.disabled\" is not supported for this model"}}`)) //nolint:errcheck
		case messages:
			w.Write([]byte(`{"stop_reason":"end_turn","content":[{"type":"thinking","thinking":""},{"type":"text","text":"Label"}]}`)) //nolint:errcheck
		default:
			w.Write([]byte(`{"status":"completed","output":[{"type":"reasoning"},{"type":"message","content":[{"type":"output_text","text":"Label"}]}]}`)) //nolint:errcheck
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A refused call counts as a failed model call of the agent, so the first call
// must already be one the model takes. Only a harness whose API does not match
// its model costs a second one.
func TestSummarizer_FirstCallIsTheOneTheModelTakes(t *testing.T) {
	const messages, responses = "/v1/messages", "/v1/responses"
	for _, tt := range []struct {
		name          string
		messagesFirst bool
		served        string
		want          []string
	}{
		{"Claude Code", true, messages, []string{messages}},
		{"another harness", false, responses, []string{responses}},
		{"Claude Code, model served on responses only", true, responses, []string{messages, responses}},
		{"another harness, model served on messages only", false, messages, []string{responses, messages}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var paths []string
			var bodies []map[string]any
			srv := strictServer(t, tt.served, &paths, &bodies)
			got, err := newSummarizer(logging.NewLogger()).Summarize(context.Background(), srv.URL, "m", "x", tt.messagesFirst)
			if err != nil || got != "Label" {
				t.Fatalf("summary = %q, %v", got, err)
			}
			if !slices.Equal(paths, tt.want) {
				t.Errorf("calls = %v, want %v", paths, tt.want)
			}
			// The thinking of the model shares the limit with the label.
			last := bodies[len(bodies)-1]
			if last["max_tokens"] != float64(1024) && last["max_output_tokens"] != float64(1024) {
				t.Errorf("limit of %v is not 1024", last)
			}
		})
	}
}

// Any refusal other than "not supported on this endpoint" ends the attempt.
func TestSummarizer_OtherRefusalIsNotRetried(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusForbidden, http.StatusInternalServerError} {
		for _, messagesFirst := range []bool{true, false} {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.WriteHeader(status)
				w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"thinking: unsupported"}}`)) //nolint:errcheck
			}))
			if _, err := newSummarizer(logging.NewLogger()).Summarize(context.Background(), srv.URL, "m", "x", messagesFirst); err == nil {
				t.Errorf("%d: no error", status)
			}
			if calls != 1 {
				t.Errorf("%d: calls = %d, want 1", status, calls)
			}
			srv.Close()
		}
	}
}

// responsesServer rejects /v1/messages with the gateway's real Anthropic-format 400 (no top-level code) and answers
// /v1/responses with respStatus/respBody, recording each path and Responses body.
func responsesServer(respStatus int, respBody string, paths *[]string, body *map[string]any) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*paths = append(*paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/v1/responses") {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, body)
			w.WriteHeader(respStatus)
			w.Write([]byte(respBody)) //nolint:errcheck
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"provider bedrock error [MODEL_NOT_SUPPORTED]: model \"us.openai.gpt-6-sol\" is not supported on the Anthropic Messages API endpoint"}}`)) //nolint:errcheck
	}))
}

const responsesReply = `{"status":"completed","output":[` +
	`{"type":"reasoning","summary":[]},` +
	`{"type":"message","content":[{"type":"output_text","text":"Audit the repo for secrets"}]}]}`

func TestSummarizer_FallsBackToResponsesWhenModelNotSupported(t *testing.T) {
	var paths []string
	var body map[string]any
	srv := responsesServer(http.StatusOK, responsesReply, &paths, &body)
	defer srv.Close()

	s := newSummarizer(logging.NewLogger())
	got, err := s.Summarize(context.Background(), srv.URL+"/run/run-9", "openai/gpt-6-sol", "audit the repo", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "Audit the repo for secrets" {
		t.Errorf("summary = %q", got)
	}
	// Exactly one Messages call, then one Responses call on the per-run path.
	want := []string{"/run/run-9/v1/messages", "/run/run-9/v1/responses"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Errorf("paths = %v, want %v", paths, want)
	}
	if body["model"] != "openai/gpt-6-sol" || body["instructions"] != summarizerSystemPrompt {
		t.Errorf("model/instructions wrong: %v", body)
	}
	if in, _ := body["input"].(string); !strings.Contains(in, "audit the repo") {
		t.Errorf("input = %q", in)
	}
	if body["max_output_tokens"] != float64(1024) {
		t.Errorf("max_output_tokens = %v, want 1024", body["max_output_tokens"])
	}
	for _, k := range []string{"thinking", "temperature", "stream", "reasoning"} {
		if _, ok := body[k]; ok {
			t.Errorf("Responses body must not carry %q", k)
		}
	}
}

func TestSummarizer_ResponsesWithoutOutputTextFallsBackToFirstLine(t *testing.T) {
	var paths []string
	var body map[string]any
	srv := responsesServer(http.StatusOK, `{"output":[{"type":"reasoning"}]}`, &paths, &body)
	defer srv.Close()

	s := newSummarizer(logging.NewLogger())
	got, err := s.Summarize(context.Background(), srv.URL+"/run/run-9", "openai/gpt-6-sol", "\nfirst line\nsecond", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "first line" {
		t.Errorf("summary = %q, want first line", got)
	}
}

func TestSummarizer_ResponsesNon200ReturnsError(t *testing.T) {
	var paths []string
	var body map[string]any
	srv := responsesServer(http.StatusInternalServerError, `{"message":"boom"}`, &paths, &body)
	defer srv.Close()

	s := newSummarizer(logging.NewLogger())
	if _, err := s.Summarize(context.Background(), srv.URL+"/run/run-9", "openai/gpt-6-sol", "x", true); err == nil {
		t.Fatal("expected an error")
	}
	if len(paths) != 2 {
		t.Errorf("paths = %v, want one Messages and one Responses call", paths)
	}
}
