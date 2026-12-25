package inferencegw

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// silentStream is a connector whose streams send nothing until the call ends.
type silentStream struct {
	stubConnector
	opened chan struct{}
}

func (s *silentStream) ChatCompletionStream(ctx context.Context, _ openai.ChatCompletionNewParams) (<-chan OpenAIStreamResult, error) {
	close(s.opened)
	return scriptedStream[OpenAIStreamResult](ctx, nil, true), nil
}

// twoRoutes is a service whose model a/m routes to first and then second, and
// whose model a/off is disabled.
func twoRoutes(first, second ProviderConnector) (*Service, *mockInferenceUsageRepository) {
	router := NewRoutingEngine(map[ProviderName]ProviderConnector{"bedrock": first, "azure": second}, nil, nil)
	routes := []VirtualModelRoute{
		{ID: "1", Provider: "bedrock", ModelID: "m1", Priority: 1, Enabled: true},
		{ID: "2", Provider: "azure", ModelID: "m2", Priority: 2, Enabled: true},
	}
	router.LoadVirtualCatalog(newTestSnap([]VirtualModel{
		{Family: "a", Name: "m", Strategy: VirtualStrategyPriority, Enabled: true, Routes: routes},
		{Family: "a", Name: "off", Strategy: VirtualStrategyPriority, Enabled: false, Routes: routes},
		{Family: "a", Name: "unrouted", Strategy: VirtualStrategyPriority, Enabled: true,
			Routes: []VirtualModelRoute{{ID: "3", Provider: "bedrock", ModelID: "m1", Priority: 1}}},
	}, nil))
	records := newMockUsageRepo()
	allow := true
	eval := &stubEvaluator{checkAllow: &allow, allowedCandidateIDs: map[string]bool{"a:m": true, "a:off": true, "a:unrouted": true}}
	return NewService(eval, router, dollarAToken{}, records, &mockSpendCounter{}, logging.NewLoggerWithOutput(io.Discard)), records
}

// drainedStream is what a stream gave the client: how many items and the error
// that ended it.
type drainedStream struct {
	items int
	err   error
}

// streamOpeners open a stream on each API and read it to its end.
func streamOpeners() map[string]func(context.Context, *Service) (drainedStream, error) {
	return map[string]func(context.Context, *Service) (drainedStream, error){
		"chat": func(ctx context.Context, s *Service) (got drainedStream, err error) {
			ch, err := s.ChatCompletionStream(ctx, openai.ChatCompletionNewParams{Model: "a/m"})
			if err != nil {
				return got, err
			}
			for r := range ch {
				got.items, got.err = got.items+1, errors.Join(got.err, r.Err)
			}
			return got, nil
		},
		"messages": func(ctx context.Context, s *Service) (got drainedStream, err error) {
			ch, err := s.AnthropicMessagesStream(ctx, anthropic.MessageNewParams{Model: "a/m"})
			if err != nil {
				return got, err
			}
			for e := range ch {
				got.items, got.err = got.items+1, errors.Join(got.err, e.Err)
			}
			return got, nil
		},
		"responses": func(ctx context.Context, s *Service) (got drainedStream, err error) {
			ch, err := s.ResponsesStream(ctx, responses.ResponseNewParams{Model: "a/m"})
			if err != nil {
				return got, err
			}
			for r := range ch {
				got.items, got.err = got.items+1, errors.Join(got.err, r.Err)
			}
			return got, nil
		},
	}
}

// streaming sends one item on each API, then err when it is set.
func streaming(t *testing.T, items bool, err error) *scriptedConnector {
	t.Helper()
	c := &scriptedConnector{}
	if items {
		c.chat = []OpenAIStreamResult{chatChunk(t, `{"id":"1","choices":[{"index":0,"delta":{"content":"hi"}}]}`)}
		c.messages = []AnthropicStreamEvent{messageEvent(t, messageStart)}
		c.responses = []ResponsesStreamResult{responseEvent(t, `{"type":"response.output_text.delta","delta":"hi"}`)}
	}
	if err != nil {
		c.chat = append(c.chat, OpenAIStreamResult{Err: err})
		c.messages = append(c.messages, AnthropicStreamEvent{Err: err})
		c.responses = append(c.responses, ResponsesStreamResult{Err: err})
	}
	return c
}

func unavailable() error {
	return &ConnectorError{Provider: "bedrock", Code: "PROVIDER_UNAVAILABLE", HTTPStatus: http.StatusServiceUnavailable, Retryable: true, Underlying: errors.New("503")}
}

func TestStreamFallback_TheNextRouteServesAStreamThatFailsBeforeAnEvent(t *testing.T) {
	for name, open := range streamOpeners() {
		t.Run(name, func(t *testing.T) {
			svc, records := twoRoutes(streaming(t, false, unavailable()), streaming(t, true, nil))

			got, err := open(ctxWithClaims(t), svc)

			if err != nil || got.err != nil || got.items != 1 {
				t.Fatalf("stream = %d items, %v, %v, want the second route's", got.items, got.err, err)
			}
			if len(records.records) != 1 || records.records[0].ModelID != "m2" || records.records[0].RetryCount != 2 {
				t.Errorf("records = %+v, want one for the second route after two retries", records.records)
			}
		})
	}
}

func TestStreamFallback_EveryRouteFailingIsAnErrorAndNoStream(t *testing.T) {
	for name, open := range streamOpeners() {
		t.Run(name, func(t *testing.T) {
			svc, records := twoRoutes(streaming(t, false, unavailable()), streaming(t, false, unavailable()))

			_, err := open(ctxWithClaims(t), svc)

			if apiErr := inferenceErrorResponse(err); err == nil || apiErr.StatusCode != http.StatusServiceUnavailable {
				t.Fatalf("err = %v, want a 503", err)
			}
			if len(records.records) != 1 || records.records[0].Status != UsageStatusProviderError {
				t.Errorf("records = %+v, want one provider_error", records.records)
			}
		})
	}
}

func TestStreamFallback_AFailureAfterTheFirstEventKeepsTheRoute(t *testing.T) {
	for name, open := range streamOpeners() {
		t.Run(name, func(t *testing.T) {
			svc, records := twoRoutes(streaming(t, true, unavailable()), streaming(t, true, nil))

			got, err := open(ctxWithClaims(t), svc)

			if err != nil || got.err == nil || got.items != 2 {
				t.Fatalf("stream = %d items, %v, %v, want one event and the error", got.items, got.err, err)
			}
			if len(records.records) != 1 || records.records[0].ModelID != "m1" {
				t.Errorf("records = %+v, want the first route only", records.records)
			}
		})
	}
}

func TestStreamFallback_AClientThatLeavesDuringTheWaitEndsIt(t *testing.T) {
	first := &silentStream{opened: make(chan struct{})}
	second := streaming(t, true, nil)
	svc, records := twoRoutes(first, second)
	ctx, leave := context.WithCancel(ctxWithClaims(t))
	go func() {
		<-first.opened
		leave()
	}()

	_, err := svc.ChatCompletionStream(ctx, openai.ChatCompletionNewParams{Model: "a/m"})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the canceled wait", err)
	}
	if len(records.records) != 1 || records.records[0].Status != UsageStatusCanceled || records.records[0].EstimatedCostUSD != 0 {
		t.Errorf("records = %+v, want one canceled with no cost", records.records)
	}
}

// Both the end of the context and the closed stream are ready, so the select
// takes either. Each must be the canceled wait.
func TestAwaitFirst_AStreamThatEndsBecauseTheClientLeft(t *testing.T) {
	ctx, leave := context.WithCancel(context.Background())
	leave()
	closed := make(chan error)
	close(closed)
	for range 100 {
		if _, err := awaitFirst(ctx, closed, nil, func(err error) error { return err }); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want the canceled wait", err)
		}
	}
	if _, err := awaitFirst(context.Background(), closed, nil, func(err error) error { return err }); err != nil {
		t.Errorf("err = %v for a stream that ended by itself, want none", err)
	}
}

func TestRetryTargets_NoAttemptAfterTheClientLeaves(t *testing.T) {
	ctx, leave := context.WithCancel(context.Background())
	targets := []RouteTarget{{Provider: ProviderBedrock}, {Provider: ProviderVertexAI}}
	var calls int

	started := time.Now()
	_, _, _, err := retryTargets(ctx, retryTestService(), targets, CapabilityChat, "retry",
		func(ProviderConnector, RouteTarget) (struct{}, error) {
			calls++
			leave()
			return struct{}{}, &ConnectorError{Code: "THROTTLED", Retryable: true}
		})

	if calls != 1 || err == nil {
		t.Errorf("calls = %d, err = %v, want one call and its error", calls, err)
	}
	if waited := time.Since(started); waited >= retryBackoff {
		t.Errorf("waited %v after the client left", waited)
	}
}

func TestRetryTargets_NoWaitAfterTheLastAttempt(t *testing.T) {
	var calls int
	started := time.Now()

	_, _, _, _ = retryTargets(context.Background(), retryTestService(), []RouteTarget{{Provider: ProviderBedrock}}, CapabilityChat, "retry",
		func(ProviderConnector, RouteTarget) (struct{}, error) {
			calls++
			return struct{}{}, &ConnectorError{Code: "THROTTLED", Retryable: true}
		})

	if waited := time.Since(started); calls != 2 || waited >= 2*retryBackoff {
		t.Errorf("calls = %d in %v, want 2 with one wait between them", calls, waited)
	}
}

// A model the catalog holds but that no call can reach is the client's to fix.
func TestUnroutableModelIsAClientError(t *testing.T) {
	for model, why := range map[string]string{"a/off": "disabled", "a/unrouted": "no enabled route"} {
		t.Run(why, func(t *testing.T) {
			svc, _ := twoRoutes(&scriptedConnector{}, &scriptedConnector{})

			_, err := svc.ChatCompletion(ctxWithClaims(t), openai.ChatCompletionNewParams{Model: model})

			got := inferenceErrorResponse(err)
			if got.StatusCode != http.StatusBadRequest || got.Code != "invalid_request" {
				t.Errorf("answer = %d %s, want 400 invalid_request", got.StatusCode, got.Code)
			}
			if !strings.Contains(got.Message, model) || !strings.Contains(got.Message, why) {
				t.Errorf("message = %q, want the model and that it is %s", got.Message, why)
			}
		})
	}
}
