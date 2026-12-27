package bridge

import (
	"context"
	"errors"
	"io"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	"github.com/openai/openai-go/v3/responses"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/convert"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// AnthropicResponsesBridge translates Responses API calls to the Anthropic
// Messages API. It is provider-agnostic — the same bridge works for any
// connector that holds an *anthropic.Client (Bedrock, Vertex AI, etc.).
type AnthropicResponsesBridge struct {
	client   *anthropic.Client
	provider inferencegw.ProviderName
	logger   logging.Logger
}

// NewAnthropicResponsesBridge constructs a bridge for the given Anthropic client.
func NewAnthropicResponsesBridge(
	client *anthropic.Client,
	provider inferencegw.ProviderName,
	logger logging.Logger,
) *AnthropicResponsesBridge {
	return &AnthropicResponsesBridge{
		client:   client,
		provider: provider,
		logger:   logger,
	}
}

// Execute translates a Responses API request to Anthropic Messages API,
// executes it, and translates the result back to a Responses API response.
func (b *AnthropicResponsesBridge) Execute(ctx context.Context, params responses.ResponseNewParams) (*inferencegw.ResponsesResult, error) {
	b.logger.Debug(ctx, "bridge: anthropic responses execute start",
		logging.Field{Key: "model", Value: params.Model},
	)

	anthropicParams, err := convert.ResponsesParamsToAnthropicParams(ctx, params)
	if err != nil {
		return nil, convert.WrapTranslationError(b.provider, err)
	}

	accumulated, _, err := convert.AccumulateAnthropicStream(ctx, b.client.Messages.NewStreaming(ctx, anthropicParams), b.provider)
	if err != nil {
		return nil, err
	}

	resp := convert.AnthropicMessageToResponsesResponse(accumulated, convert.ResponsesToolNames(params.Tools))
	b.logger.Debug(ctx, "bridge: anthropic responses execute done",
		logging.Field{Key: "status", Value: string(resp.Status)},
	)
	return &inferencegw.ResponsesResult{
		Response:            resp,
		CacheCreationTokens: accumulated.Usage.CacheCreationInputTokens,
	}, nil
}

// ExecuteStream translates a Responses API streaming request to Anthropic
// Messages API streaming events, translating each event back to Responses API
// stream events forwarded on the returned channel.
func (b *AnthropicResponsesBridge) ExecuteStream(ctx context.Context, params responses.ResponseNewParams) (<-chan inferencegw.ResponsesStreamResult, error) {
	b.logger.Debug(ctx, "bridge: anthropic responses stream start",
		logging.Field{Key: "model", Value: params.Model},
	)

	anthropicParams, err := convert.ResponsesParamsToAnthropicParams(ctx, params)
	if err != nil {
		return nil, convert.WrapTranslationError(b.provider, err)
	}

	stream := b.client.Messages.NewStreaming(ctx, anthropicParams)

	ch := make(chan inferencegw.ResponsesStreamResult, 32)
	go func() {
		defer close(ch)
		defer stream.Close()

		state := convert.NewAnthropicResponsesStreamState(convert.ResponsesToolNames(params.Tools))
		var completed bool
		for stream.Next() {
			for _, ev := range convert.AnthropicEventToResponsesEvents(stream.Current(), state) {
				if ev.Type == "response.completed" {
					completed = true
				}
				ch <- inferencegw.ResponsesStreamResult{Event: ev, CacheCreationTokens: state.CacheWriteTokens()}
			}
		}
		if err := unfinished(b.provider, stream.Err(), completed); err != nil {
			b.logger.Error(ctx, "bridge: anthropic responses stream error",
				logging.Field{Key: "error", Value: convert.LogMessage(err)},
			)
			ch <- inferencegw.ResponsesStreamResult{Err: convert.MapAnthropicError(b.provider, err)}
		}
	}()

	return ch, nil
}

// errUnfinished is a stream that ended cleanly before the end of its answer.
var errUnfinished = errors.New("the stream ended before the end of the answer")

// unfinished is why a stream that has been read to its end gave no
// response.completed, nil when it did: SDKs latch on that event, and an error
// after it only confuses them.
func unfinished(provider inferencegw.ProviderName, streamErr error, completed bool) error {
	if completed {
		return nil
	}
	if streamErr != nil && !errors.Is(streamErr, io.EOF) {
		return streamErr
	}
	return &inferencegw.ConnectorError{
		Provider:        provider,
		Code:            "PROVIDER_ERROR",
		Retryable:       true,
		Underlying:      errUnfinished,
		ProviderMessage: "the provider ended its answer before it was complete",
	}
}
