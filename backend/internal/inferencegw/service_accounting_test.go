package inferencegw

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// scriptedConnector answers every call with 1000 prompt and 1000 completion
// tokens, and streams what the real connectors do: every error arrives on the
// channel.
type scriptedConnector struct {
	stubConnector
	chat      []OpenAIStreamResult
	messages  []AnthropicStreamEvent
	responses []ResponsesStreamResult
	// hang keeps a stream open after its items until the call's context ends.
	hang bool
	// sentChat is the last streaming chat request.
	sentChat openai.ChatCompletionNewParams
}

func scriptedStream[T any](ctx context.Context, items []T, hang bool) <-chan T {
	ch := make(chan T, len(items))
	for _, item := range items {
		ch <- item
	}
	go func() {
		defer close(ch)
		if hang {
			<-ctx.Done()
		}
	}()
	return ch
}

func (s *scriptedConnector) ChatCompletionStream(ctx context.Context, params openai.ChatCompletionNewParams) (<-chan OpenAIStreamResult, error) {
	s.sentChat = params
	return scriptedStream(ctx, s.chat, s.hang), nil
}

func (s *scriptedConnector) AnthropicMessagesStream(ctx context.Context, _ anthropic.MessageNewParams) (<-chan AnthropicStreamEvent, error) {
	return scriptedStream(ctx, s.messages, s.hang), nil
}

func (s *scriptedConnector) ResponsesStream(ctx context.Context, _ responses.ResponseNewParams) (<-chan ResponsesStreamResult, error) {
	return scriptedStream(ctx, s.responses, s.hang), nil
}

func (s *scriptedConnector) ChatCompletion(context.Context, openai.ChatCompletionNewParams) (*OpenAIResult, error) {
	return &OpenAIResult{Completion: &openai.ChatCompletion{Usage: openai.CompletionUsage{PromptTokens: 1000, CompletionTokens: 1000}}}, nil
}

func (s *scriptedConnector) AnthropicMessages(context.Context, anthropic.MessageNewParams) (*anthropic.Message, error) {
	return &anthropic.Message{Usage: anthropic.Usage{InputTokens: 1000, OutputTokens: 1000}}, nil
}

func (s *scriptedConnector) Responses(context.Context, responses.ResponseNewParams) (*ResponsesResult, error) {
	return &ResponsesResult{Response: &responses.Response{Usage: responses.ResponseUsage{InputTokens: 1000, OutputTokens: 1000}}}, nil
}

func (s *scriptedConnector) Embeddings(context.Context, openai.EmbeddingNewParams) (*openai.CreateEmbeddingResponse, error) {
	return &openai.CreateEmbeddingResponse{Usage: openai.CreateEmbeddingResponseUsage{PromptTokens: 1000}}, nil
}

func (s *scriptedConnector) SystemOne(context.Context, SystemOneRequest) (*SystemOneResult, error) {
	return &SystemOneResult{InputTokens: 1000, OutputTokens: 1000}, nil
}

// liveUsageRepo refuses a write on a dead context, as Postgres does.
type liveUsageRepo struct{ *mockInferenceUsageRepository }

func (r liveUsageRepo) Create(ctx context.Context, rec InferenceUsageRecord) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.mockInferenceUsageRepository.Create(ctx, rec)
}

// liveSpendCounter refuses a write on a dead context, as Redis does.
type liveSpendCounter struct{ *mockSpendCounter }

func (c liveSpendCounter) IncrementSpends(ctx context.Context, scopes SpendScopes, categories []policy.BudgetCategory, amount float64) (policy.BudgetSpends, error) {
	if err := ctx.Err(); err != nil {
		return policy.BudgetSpends{}, err
	}
	return c.mockSpendCounter.IncrementSpends(ctx, scopes, categories, amount)
}

// dollarAToken prices every input and output token at one dollar.
type dollarAToken struct{}

func (dollarAToken) Start(context.Context)         {}
func (dollarAToken) Refresh(context.Context) error { return nil }
func (dollarAToken) ReasoningEfforts(ProviderName, string) []Effort {
	return nil
}
func (dollarAToken) Price(ProviderName, string) (ModelPricing, bool) {
	return ModelPricing{InputCostPerMillion: 1e6, OutputCostPerMillion: 1e6}, true
}

type accountingFixture struct {
	svc     *Service
	records *mockInferenceUsageRepository
	counter *mockSpendCounter
}

func newAccountingFixture(connector ProviderConnector) accountingFixture {
	router := NewRoutingEngine(map[ProviderName]ProviderConnector{"bedrock": connector}, nil, nil)
	router.LoadVirtualCatalog(newTestSnap([]VirtualModel{{
		Family: "a", Name: "m", Strategy: VirtualStrategyPriority, Enabled: true,
		Routes: []VirtualModelRoute{{ID: "1", Provider: "bedrock", ModelID: "m1", Priority: 1, Enabled: true}},
	}}, nil))
	records, counter := newMockUsageRepo(), &mockSpendCounter{}
	allow := true
	eval := &stubEvaluator{checkAllow: &allow, allowedCandidateIDs: map[string]bool{"a:m": true}}
	svc := NewService(eval, router, dollarAToken{}, liveUsageRepo{records}, liveSpendCounter{counter}, logging.NewLoggerWithOutput(io.Discard))
	return accountingFixture{svc: svc, records: records, counter: counter}
}

// only returns the one record the call wrote.
func (f accountingFixture) only(t *testing.T) InferenceUsageRecord {
	t.Helper()
	f.records.mu.Lock()
	defer f.records.mu.Unlock()
	if len(f.records.records) != 1 {
		t.Fatalf("usage records = %d, want 1", len(f.records.records))
	}
	return f.records.records[0]
}

// charged checks that the record has a cost and that the counters grew by it.
func (f accountingFixture) charged(t *testing.T, rec InferenceUsageRecord) {
	t.Helper()
	if rec.EstimatedCostUSD <= 0 || f.counter.incremented != rec.EstimatedCostUSD {
		t.Errorf("cost = %v, counters grew by %v, want the same amount above zero", rec.EstimatedCostUSD, f.counter.incremented)
	}
}

func TestAccounting_AFinishedCallIsRecordedAfterTheClientLeft(t *testing.T) {
	calls := map[string]func(context.Context, *Service) error{
		"chat": func(ctx context.Context, s *Service) error {
			_, err := s.ChatCompletion(ctx, openai.ChatCompletionNewParams{Model: "a/m"})
			return err
		},
		"messages": func(ctx context.Context, s *Service) error {
			_, err := s.AnthropicMessages(ctx, anthropic.MessageNewParams{Model: "a/m"})
			return err
		},
		"responses": func(ctx context.Context, s *Service) error {
			_, err := s.Responses(ctx, responses.ResponseNewParams{Model: "a/m"})
			return err
		},
		"embeddings": func(ctx context.Context, s *Service) error {
			_, err := s.Embeddings(ctx, openai.EmbeddingNewParams{Model: "a/m"})
			return err
		},
		"systemone": func(ctx context.Context, s *Service) error {
			_, err := s.SystemOne(ctx, "a/m", []byte(`{"model":"a/m"}`), 0)
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			f := newAccountingFixture(&scriptedConnector{})
			ctx, leave := context.WithCancel(ctxWithClaims(t))
			leave() // the client hangs up as the answer arrives

			if err := call(ctx, f.svc); err != nil {
				t.Fatalf("call: %v", err)
			}
			rec := f.only(t)
			if rec.Status != UsageStatusSuccess || rec.PromptTokens != 1000 {
				t.Errorf("record = %s with %d prompt tokens, want success with 1000", rec.Status, rec.PromptTokens)
			}
			f.charged(t, rec)
		})
	}
}

// ── Unfinished streams ───────────────────────────────────────────────────────

func chatChunk(t *testing.T, raw string) OpenAIStreamResult {
	t.Helper()
	var c openai.ChatCompletionChunk
	if err := c.UnmarshalJSON([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	return OpenAIStreamResult{Chunk: &c}
}

func messageEvent(t *testing.T, raw string) AnthropicStreamEvent {
	t.Helper()
	var e anthropic.MessageStreamEventUnion
	if err := e.UnmarshalJSON([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	return AnthropicStreamEvent{Event: e}
}

func responseEvent(t *testing.T, raw string) ResponsesStreamResult {
	t.Helper()
	var e responses.ResponseStreamEventUnion
	if err := e.UnmarshalJSON([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	return ResponsesStreamResult{Event: e}
}

const messageStart = `{"type":"message_start","message":{"id":"x","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":1000,"output_tokens":1}}}`

// text is 400 bytes, which the gateway estimates at 100 tokens.
var streamedText = strings.Repeat("word ", 80)

// streamCase is one stream API with a connector that sent part of an answer.
type streamCase struct {
	connector func(t *testing.T, tail error) *scriptedConnector
	// open starts the stream and returns a receive for one item, which reports
	// false when the stream has ended.
	open func(t *testing.T, ctx context.Context, s *Service) func() bool
}

func receiver[T any](t *testing.T, ch <-chan T, err error) func() bool {
	t.Helper()
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	return func() bool { _, ok := <-ch; return ok }
}

// streamCases send 400 bytes of answer. tail, when set, ends the stream as a
// provider error.
func streamCases() map[string]streamCase {
	return map[string]streamCase{
		"chat": {
			connector: func(t *testing.T, tail error) *scriptedConnector {
				c := &scriptedConnector{chat: []OpenAIStreamResult{chatChunk(t, `{"id":"1","choices":[{"index":0,"delta":{"content":"`+streamedText+`"}}]}`)}}
				if tail != nil {
					c.chat = append(c.chat, OpenAIStreamResult{Err: tail})
				}
				return c
			},
			open: func(t *testing.T, ctx context.Context, s *Service) func() bool {
				ch, err := s.ChatCompletionStream(ctx, openai.ChatCompletionNewParams{
					Model:    "a/m",
					Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage(streamedText)},
				})
				return receiver(t, ch, err)
			},
		},
		"messages": {
			connector: func(t *testing.T, tail error) *scriptedConnector {
				c := &scriptedConnector{messages: []AnthropicStreamEvent{
					messageEvent(t, `{"type":"message_start","message":{"id":"x","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":0,"output_tokens":0}}}`),
					messageEvent(t, `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`),
					messageEvent(t, `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"`+streamedText+`"}}`),
				}}
				if tail != nil {
					c.messages = append(c.messages, AnthropicStreamEvent{Err: tail})
				}
				return c
			},
			open: func(t *testing.T, ctx context.Context, s *Service) func() bool {
				ch, err := s.AnthropicMessagesStream(ctx, anthropic.MessageNewParams{
					Model:    "a/m",
					Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(streamedText))},
				})
				return receiver(t, ch, err)
			},
		},
		"responses": {
			connector: func(t *testing.T, tail error) *scriptedConnector {
				c := &scriptedConnector{responses: []ResponsesStreamResult{
					responseEvent(t, `{"type":"response.output_text.delta","delta":"`+streamedText+`"}`),
				}}
				if tail != nil {
					c.responses = append(c.responses, ResponsesStreamResult{Err: tail})
				}
				return c
			},
			open: func(t *testing.T, ctx context.Context, s *Service) func() bool {
				ch, err := s.ResponsesStream(ctx, responses.ResponseNewParams{
					Model: "a/m",
					Input: responses.ResponseNewParamsInputUnion{OfString: openai.String(streamedText)},
				})
				return receiver(t, ch, err)
			},
		},
	}
}

// checkEstimate checks a record of a stream that showed 400 bytes of output for
// a request with 400 bytes of text.
func checkEstimate(t *testing.T, f accountingFixture, status UsageStatus) {
	t.Helper()
	rec := f.only(t)
	if rec.Status != status {
		t.Errorf("status = %s, want %s", rec.Status, status)
	}
	if rec.CompletionTokens != 100 {
		t.Errorf("completion tokens = %d, want 100 estimated", rec.CompletionTokens)
	}
	if rec.PromptTokens < 100 || rec.PromptTokens > 130 {
		t.Errorf("prompt tokens = %d, want about 100 estimated", rec.PromptTokens)
	}
	if rec.TotalTokens != rec.PromptTokens+rec.CompletionTokens {
		t.Errorf("total tokens = %d, want the sum", rec.TotalTokens)
	}
	f.charged(t, rec)
}

func TestAccounting_AStreamTheClientLeavesIsChargedForWhatItSent(t *testing.T) {
	for name, tc := range streamCases() {
		t.Run(name, func(t *testing.T) {
			connector := tc.connector(t, nil)
			connector.hang = true
			f := newAccountingFixture(connector)
			ctx, leave := context.WithCancel(ctxWithClaims(t))
			next := tc.open(t, ctx, f.svc)
			for range len(connector.chat) + len(connector.messages) + len(connector.responses) {
				next()
			}

			leave()
			for next() {
			}

			checkEstimate(t, f, UsageStatusCanceled)
		})
	}
}

func TestAccounting_AStreamTheProviderBreaksOffIsCharged(t *testing.T) {
	broken := &ConnectorError{Provider: "bedrock", Code: "PROVIDER_UNAVAILABLE", Underlying: errors.New("connection reset")}
	for name, tc := range streamCases() {
		t.Run(name, func(t *testing.T) {
			f := newAccountingFixture(tc.connector(t, broken))
			next := tc.open(t, ctxWithClaims(t), f.svc)

			for next() {
			}

			checkEstimate(t, f, UsageStatusProviderError)
			if rec := f.only(t); rec.ErrorCode == nil || *rec.ErrorCode != "PROVIDER_UNAVAILABLE" {
				t.Errorf("error code = %v", rec.ErrorCode)
			}
		})
	}
}

// A count the provider reported is kept: Anthropic reports the prompt first.
func TestAccounting_AReportedPromptIsNotEstimated(t *testing.T) {
	f := newAccountingFixture(&scriptedConnector{messages: []AnthropicStreamEvent{messageEvent(t, messageStart)}, hang: true})
	ctx, leave := context.WithCancel(ctxWithClaims(t))
	ch, err := f.svc.AnthropicMessagesStream(ctx, anthropic.MessageNewParams{Model: "a/m"})
	next := receiver(t, ch, err)
	next()

	leave()
	for next() {
	}

	rec := f.only(t)
	if rec.Status != UsageStatusCanceled || rec.PromptTokens != 1000 {
		t.Errorf("record = %s with %d prompt tokens, want canceled with 1000", rec.Status, rec.PromptTokens)
	}
	f.charged(t, rec)
}

// Some providers end an answer without its token counts.
func TestAccounting_AStreamThatEndsWithoutUsageIsCharged(t *testing.T) {
	for name, tc := range streamCases() {
		t.Run(name, func(t *testing.T) {
			f := newAccountingFixture(tc.connector(t, nil))
			next := tc.open(t, ctxWithClaims(t), f.svc)
			for next() {
			}
			checkEstimate(t, f, UsageStatusSuccess)
		})
	}
	t.Run("a finished response with no counts", func(t *testing.T) {
		tc := streamCases()["responses"]
		connector := tc.connector(t, nil)
		connector.responses = append(connector.responses, responseEvent(t, `{"type":"response.completed","response":{"id":"r"}}`))
		f := newAccountingFixture(connector)
		next := tc.open(t, ctxWithClaims(t), f.svc)
		for next() {
		}
		checkEstimate(t, f, UsageStatusSuccess)
	})
}

func TestAccounting_ARefusedStreamIsFree(t *testing.T) {
	refused := &ConnectorError{Provider: "bedrock", Code: "PROVIDER_UNAVAILABLE", Underlying: errors.New("503")}
	f := newAccountingFixture(&scriptedConnector{chat: []OpenAIStreamResult{{Err: refused}}})
	ch, err := f.svc.ChatCompletionStream(ctxWithClaims(t), openai.ChatCompletionNewParams{Model: "a/m"})
	if err == nil {
		next := receiver(t, ch, err)
		for next() {
		}
	}

	rec := f.only(t)
	if rec.Status != UsageStatusProviderError || rec.EstimatedCostUSD != 0 || f.counter.incremented != 0 {
		t.Errorf("record = %s, cost %v, counters %v, want provider_error and no cost", rec.Status, rec.EstimatedCostUSD, f.counter.incremented)
	}
}

// A client that leaves after the provider's usage has a finished call.
func TestAccounting_AStreamLeftAfterItsUsageIsASuccess(t *testing.T) {
	f := newAccountingFixture(&scriptedConnector{hang: true, chat: []OpenAIStreamResult{
		chatChunk(t, `{"id":"1","choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":"stop"}]}`),
		chatChunk(t, `{"id":"1","choices":[],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`),
	}})
	ctx, leave := context.WithCancel(ctxWithClaims(t))
	ch, err := f.svc.ChatCompletionStream(ctx, openai.ChatCompletionNewParams{Model: "a/m"})
	next := receiver(t, ch, err)
	next()
	next()

	leave()
	for next() {
	}

	rec := f.only(t)
	if rec.Status != UsageStatusSuccess || rec.PromptTokens != 3 || rec.CompletionTokens != 4 {
		t.Errorf("record = %s %d/%d, want success 3/4", rec.Status, rec.PromptTokens, rec.CompletionTokens)
	}
}

// An image's data is not text, so the estimate leaves it out.
func TestRequestTextBytes(t *testing.T) {
	image := strings.Repeat("A", 4000)
	chat := openai.ChatCompletionNewParams{Model: "m", Messages: []openai.ChatCompletionMessageParamUnion{
		openai.UserMessage([]openai.ChatCompletionContentPartUnionParam{
			openai.TextContentPart("what is this"),
			openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{URL: "data:image/png;base64," + image}),
		}),
	}}
	messages := anthropic.MessageNewParams{Model: "m", MaxTokens: 5, Messages: []anthropic.MessageParam{
		anthropic.NewUserMessage(anthropic.NewTextBlock("what is this"), anthropic.NewImageBlockBase64("image/png", image)),
	}}
	for name, params := range map[string]any{"chat": chat, "messages": messages} {
		if n := requestTextBytes(params); n < len("what is this") || n > 100 {
			t.Errorf("%s: text bytes = %d, want the text without the image", name, n)
		}
	}
}

func TestExtractFailureDetails_CutsBetweenCharactersAndDropsNUL(t *testing.T) {
	long := strings.Repeat("x", maxProviderMessageLen-1) + "é"
	got := *extractFailureDetails(&ConnectorError{ProviderMessage: long}).ProviderErrorMessage
	if !utf8.ValidString(got) || got != strings.Repeat("x", maxProviderMessageLen-1) {
		t.Errorf("message ends %q (valid UTF-8 %v), want the cut before the split character", got[len(got)-3:], utf8.ValidString(got))
	}
	got = *extractFailureDetails(&ConnectorError{ProviderMessage: "a\x00b\xffc"}).ProviderErrorMessage
	if got != "abc" {
		t.Errorf("message = %q, want NUL and invalid bytes dropped", got)
	}
}

// A chat completion names its usage row and its cost in headers, and leaves out what is not known.
func TestChatCompletions_UsageHeaders(t *testing.T) {
	f := newAccountingFixture(&scriptedConnector{})
	c := &Controller{svc: f.svc, logger: logging.NewLoggerWithOutput(io.Discard)}
	ask := func() http.Header {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/chat/completions", strings.NewReader(`{"model":"a/m","messages":[]}`)).WithContext(ctxWithClaims(t))
		c.handleChatCompletions(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", w.Code, w.Body)
		}
		return w.Header()
	}
	h, rec := ask(), f.only(t)
	if h.Get(inference.HeaderUsageID) != rec.ID || h.Get(inference.HeaderCostUSD) != "2000.0000000000" {
		t.Errorf("headers = %v, want usage %s and cost 2000", h, rec.ID)
	}
	f.svc.pricing = NewStaticPricingCache(nil)
	if h = ask(); h.Get(inference.HeaderUsageID) == "" || h.Values(inference.HeaderCostUSD) != nil {
		t.Errorf("headers of a model without a price = %v, want a usage id and no cost", h)
	}
}
