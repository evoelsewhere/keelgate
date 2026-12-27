package inferencegw

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/respjson"
	"github.com/openai/openai-go/v3/responses"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// usageWriteTimeout bounds a usage write and its counters, which outlive the
// request.
const usageWriteTimeout = 10 * time.Second

// detached is ctx for a usage or counter write. The call happened, so a client
// that has left does not stop its record.
func detached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), usageWriteTimeout)
}

// ─── What a stream showed ────────────────────────────────────────────────────

// streamTally is what a stream has shown of its cost so far.
type streamTally struct {
	// outputBytes is the length of the text, reasoning and tool arguments
	// received.
	outputBytes int
	// usageSeen and finishSeen report that the provider sent its token counts
	// and the end of its answer.
	usageSeen, finishSeen bool
	// anthropicWrites reports that Anthropic's API counted the cache writes.
	anthropicWrites bool
	// failedUsage is what a response.failed event reported.
	failedUsage      responses.ResponseUsage
	failedCacheWrite int
}

// complete reports that the provider's answer and its counts both arrived.
func (t *streamTally) complete() bool { return t.usageSeen && t.finishSeen }

func (t *streamTally) chat(r OpenAIStreamResult) {
	t.anthropicWrites = t.anthropicWrites || r.CacheCreationTokens > 0
	if r.Chunk == nil {
		return
	}
	if u := r.Chunk.Usage; u.PromptTokens > 0 || u.CompletionTokens > 0 {
		t.usageSeen = true
	}
	for _, c := range r.Chunk.Choices {
		d := c.Delta
		reasoningContent, reasoning := chatReasoning(d.JSON.ExtraFields)
		t.outputBytes += len(d.Content) + len(d.Refusal) + len(reasoningContent) + len(reasoning)
		for _, call := range d.ToolCalls {
			t.outputBytes += len(call.Function.Arguments)
		}
		if c.FinishReason != "" {
			t.finishSeen = true
		}
	}
}

// LargestUsage is the larger of a and b in each count. OpenAI sends the usage of
// a stream once, at its end. Others, such as xAI, send the counts so far with
// every chunk, so the chunks of one stream must not be added up.
func LargestUsage(a, b openai.CompletionUsage) openai.CompletionUsage {
	out := openai.CompletionUsage{
		PromptTokens:     max(a.PromptTokens, b.PromptTokens),
		CompletionTokens: max(a.CompletionTokens, b.CompletionTokens),
		TotalTokens:      max(a.TotalTokens, b.TotalTokens),
	}
	out.PromptTokensDetails.CachedTokens = max(a.PromptTokensDetails.CachedTokens, b.PromptTokensDetails.CachedTokens)
	out.PromptTokensDetails.CacheWriteTokens = max(a.PromptTokensDetails.CacheWriteTokens, b.PromptTokensDetails.CacheWriteTokens)
	out.CompletionTokensDetails.ReasoningTokens = max(a.CompletionTokensDetails.ReasoningTokens, b.CompletionTokensDetails.ReasoningTokens)
	return out
}

// chatReasoning reads the two names providers give a chat delta's reasoning
// text. The SDK has no field for either.
func chatReasoning(extra map[string]respjson.Field) (reasoningContent, reasoning string) {
	read := func(key string) (text string) {
		if field, ok := extra[key]; ok {
			_ = json.Unmarshal([]byte(field.Raw()), &text)
		}
		return text
	}
	return read("reasoning_content"), read("reasoning")
}

// messages reads an Anthropic event. Its message_start counts the prompt, and
// only message_delta counts the output.
func (t *streamTally) messages(e AnthropicStreamEvent) {
	t.anthropicWrites = true
	switch e.Event.Type {
	case "content_block_start":
		t.outputBytes += len(e.Event.ContentBlock.Text)
	case "content_block_delta":
		d := e.Event.Delta
		t.outputBytes += len(d.Text) + len(d.Thinking) + len(d.PartialJSON)
	case "message_delta":
		t.usageSeen, t.finishSeen = true, true
	}
}

func (t *streamTally) responses(r ResponsesStreamResult) {
	t.anthropicWrites = t.anthropicWrites || r.CacheCreationTokens > 0
	switch kind := r.Event.Type; {
	case kind == "response.completed" || kind == "response.incomplete":
		u := r.Event.Response.Usage
		t.usageSeen, t.finishSeen = u.InputTokens > 0 || u.OutputTokens > 0, true
	case kind == "response.failed":
		u := r.Event.Response.Usage
		t.failedUsage, t.failedCacheWrite = u, cacheWriteTokens(r.CacheCreationTokens, u.InputTokensDetails.CacheWriteTokens)
	case strings.HasSuffix(kind, ".delta") && !strings.Contains(kind, "audio"):
		t.outputBytes += len(r.Event.Delta)
	}
}

// streamStatus is how a stream that reached a provider ended. A client that
// leaves after the answer and its counts arrived had a finished call.
func streamStatus(ctx context.Context, tally *streamTally, streamErr error) UsageStatus {
	gone := streamErr == nil && ctx.Err() != nil || errors.Is(streamErr, errClientDisconnected)
	switch {
	case tally.complete() && (gone || streamErr == nil):
		return UsageStatusSuccess
	case gone:
		return UsageStatusCanceled
	case streamErr != nil:
		return UsageStatusProviderError
	default:
		return UsageStatusSuccess
	}
}

// ─── The estimate ────────────────────────────────────────────────────────────

// tokenCounts are a call's tokens in the disjoint buckets that are priced.
type tokenCounts struct {
	prompt, completion, cacheRead, cacheWrite int
}

// settle fills the counts of a stream that ended well when its provider did not
// send them.
func (t *streamTally) settle(params any, c tokenCounts) tokenCounts {
	if t.usageSeen {
		return c
	}
	return estimateUnfinished(params, c, t.outputBytes)
}

// estimateUnfinished fills the counts the provider of an unfinished stream did
// not report. A count it did report is kept. A stream that showed neither
// content nor usage stays free.
func estimateUnfinished(params any, c tokenCounts, outputBytes int) tokenCounts {
	if c == (tokenCounts{}) && outputBytes == 0 {
		return c
	}
	if c.prompt+c.cacheRead+c.cacheWrite == 0 {
		c.prompt = estimatedTokens(requestTextBytes(params))
	}
	if c.completion == 0 {
		c.completion = estimatedTokens(outputBytes)
	}
	return c
}

// estimatedTokens counts n bytes of text at 4 bytes a token.
func estimatedTokens(n int) int { return (n + 3) / 4 }

// requestTextBytes is the length of the strings a request sends as text. data:
// URLs and base64 data fields are left out.
func requestTextBytes(params any) int {
	raw, err := json.Marshal(params)
	if err != nil {
		return 0
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return 0
	}
	return textBytes(doc)
}

func textBytes(v any) int {
	n := 0
	switch v := v.(type) {
	case string:
		if !strings.HasPrefix(v, "data:") {
			n = len(v)
		}
	case []any:
		for _, e := range v {
			n += textBytes(e)
		}
	case map[string]any:
		for key, e := range v {
			if _, encoded := e.(string); key == "data" && encoded {
				continue
			}
			n += textBytes(e)
		}
	}
	return n
}

// ─── The record of an unfinished stream ──────────────────────────────────────

// unfinishedStream is a stream that ended before its provider finished it.
type unfinishedStream struct {
	principal  principal
	dialect    APIDialect
	model      string
	target     *RouteTarget
	strategy   RoutingStrategy
	retryCount int
	start      time.Time
	status     UsageStatus
	counts     tokenCounts
	// anthropicWrites is that of the stream's tally.
	anthropicWrites bool
	// err is why the stream ended, read for a provider error only.
	err error
}

// recordUnfinished records a stream that ended early and charges the tokens it
// used up to there.
func (s *Service) recordUnfinished(ctx context.Context, span trace.Span, u unfinishedStream) {
	c := u.counts
	pricing := s.resolvePricing(u.target.Provider, u.target.ModelID).forPrompt(c.prompt+c.cacheRead+c.cacheWrite).forWrites(c.cacheWrite, u.anthropicWrites)
	rec := InferenceUsageRecord{
		ID:                           uuid.NewString(),
		TenantID:                     u.principal.TenantID,
		PrincipalID:                  u.principal.PrincipalID,
		PrincipalType:                u.principal.PrincipalType,
		TokenID:                      storage.NullIfZero(u.principal.TokenID),
		APIDialect:                   u.dialect,
		Provider:                     &u.target.Provider,
		VirtualModelID:               storage.NullIfZero(u.target.VirtualModelID),
		ModelID:                      u.target.ModelID,
		ModelFamily:                  storage.NullIfZero(u.target.ModelFamily),
		RoutingStrategy:              &u.strategy,
		PromptTokens:                 c.prompt,
		CompletionTokens:             c.completion,
		TotalTokens:                  c.prompt + c.completion + c.cacheRead + c.cacheWrite,
		CacheReadInputTokens:         c.cacheRead,
		CacheCreationInputTokens:     c.cacheWrite,
		EstimatedCostUSD:             pricing.estimatedCostUSD(c.prompt, c.completion, c.cacheRead, c.cacheWrite),
		PriceUnknown:                 pricing.priceUnknown,
		EffectiveInputCostPer1M:      pricing.inputCostPer1M,
		EffectiveOutputCostPer1M:     pricing.outputCostPer1M,
		EffectiveCacheReadCostPer1M:  pricing.cacheReadCostPer1M,
		EffectiveCacheWriteCostPer1M: pricing.cacheWriteCostPer1M,
		Status:                       u.status,
		RetryCount:                   u.retryCount,
		LatencyMS:                    int(time.Since(u.start).Milliseconds()),
		CreatedAt:                    u.start.UTC(),
	}

	if u.status == UsageStatusCanceled {
		span.SetStatus(codes.Ok, "client disconnected")
		rec.ErrorCode = new("CLIENT_DISCONNECTED")
	} else {
		observability.RecordFailure(span, u.err, ErrProviderError)
		s.logProviderError(ctx, u.model, u.err)
		rec.ErrorCode = storage.NullIfZero(extractErrorCode(u.err))
		rec.FailureDetails = extractFailureDetails(u.err)
	}
	recordSpanUsage(span, u.target.ModelID, c.prompt+c.cacheRead+c.cacheWrite, c.completion, c.cacheRead, c.cacheWrite)

	if err := s.writeUsage(ctx, rec); err != nil {
		s.logger.Error(ctx, "failed to write the usage record of an unfinished stream",
			logging.Field{Key: "error", Value: err.Error()},
			logging.Field{Key: "usage_id", Value: rec.ID},
		)
		return
	}
	if rec.EstimatedCostUSD > 0 {
		s.incrementSpend(ctx, rec.TenantID, rec.PrincipalID, rec.EstimatedCostUSD)
	}
}
