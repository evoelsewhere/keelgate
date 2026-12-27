package bridge

import (
	"context"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/convert"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// ChatCompletionsResponsesBridge translates Responses API calls to the OpenAI
// Chat Completions API. Used for models that support Chat Completions but lack
// native Responses API support (e.g. non-Anthropic, non-Mantle Bedrock models).
// It is provider-agnostic — any connector holding an *openai.Client can use it.
type ChatCompletionsResponsesBridge struct {
	client   *openai.Client
	provider inferencegw.ProviderName
	logger   logging.Logger
	// givesBackReasoning is set for an endpoint that takes reasoning_content.
	givesBackReasoning bool
}

// NewChatCompletionsResponsesBridge constructs a bridge for the given OpenAI-compatible client.
func NewChatCompletionsResponsesBridge(
	client *openai.Client,
	provider inferencegw.ProviderName,
	logger logging.Logger,
) *ChatCompletionsResponsesBridge {
	return &ChatCompletionsResponsesBridge{
		client:   client,
		provider: provider,
		logger:   logger,
	}
}

// GivingBackReasoning makes the bridge send the reasoning of earlier turns that
// a request gives back, when the endpoint takes it.
func (b *ChatCompletionsResponsesBridge) GivingBackReasoning(takesIt bool) *ChatCompletionsResponsesBridge {
	b.givesBackReasoning = takesIt
	return b
}

func (b *ChatCompletionsResponsesBridge) chatParams(ctx context.Context, params responses.ResponseNewParams) (openai.ChatCompletionNewParams, error) {
	if !b.givesBackReasoning {
		ctx = inferencegw.WithoutBridgedReasoning(ctx)
	}
	out, err := convert.ResponsesParamsToChatCompletionParams(ctx, params)
	if err != nil {
		return out, convert.WrapTranslationError(b.provider, err)
	}
	return out, nil
}

// Execute translates a Responses API request to Chat Completions, executes it,
// and translates the result back to a Responses API response.
func (b *ChatCompletionsResponsesBridge) Execute(ctx context.Context, params responses.ResponseNewParams) (*inferencegw.ResponsesResult, error) {
	b.logger.Debug(ctx, "bridge: chat completions responses execute start",
		logging.Field{Key: "model", Value: params.Model},
	)

	ccParams, err := b.chatParams(ctx, params)
	if err != nil {
		return nil, err
	}

	completion, err := b.client.Chat.Completions.New(ctx, ccParams)
	if err != nil {
		return nil, convert.MapOpenAIError(b.provider, err)
	}

	resp := convert.ChatCompletionToResponsesResponse(completion, convert.ResponsesToolNames(params.Tools))
	b.logger.Debug(ctx, "bridge: chat completions responses execute done",
		logging.Field{Key: "status", Value: string(resp.Status)},
	)
	return &inferencegw.ResponsesResult{Response: resp}, nil
}

// ExecuteStream translates a Responses API streaming request to Chat Completions
// streaming, translating each chunk back to Responses API stream events forwarded
// on the returned channel.
func (b *ChatCompletionsResponsesBridge) ExecuteStream(ctx context.Context, params responses.ResponseNewParams) (<-chan inferencegw.ResponsesStreamResult, error) {
	b.logger.Debug(ctx, "bridge: chat completions responses stream start",
		logging.Field{Key: "model", Value: params.Model},
	)

	ccParams, err := b.chatParams(ctx, params)
	if err != nil {
		return nil, err
	}

	// Request usage in the trailing chunk so token counts are available for billing.
	ccParams.StreamOptions = openai.ChatCompletionStreamOptionsParam{
		IncludeUsage: openai.Bool(true),
	}

	stream := b.client.Chat.Completions.NewStreaming(ctx, ccParams)

	ch := make(chan inferencegw.ResponsesStreamResult, 32)
	go func() {
		defer close(ch)
		defer stream.Close()

		state := convert.NewChatCompletionsStreamState(convert.ResponsesToolNames(params.Tools))
		var completed bool
		for stream.Next() {
			for _, ev := range convert.ChatCompletionChunkToResponsesEvents(stream.Current(), state) {
				if ev.Type == "response.completed" {
					completed = true
				}
				ch <- inferencegw.ResponsesStreamResult{Event: ev}
			}
		}
		// A provider that ends without a chunk of usage alone still gets its
		// terminal event, with the counts that did arrive.
		if ev := state.FlushPendingCompletion(); ev != nil {
			completed = true
			ch <- inferencegw.ResponsesStreamResult{Event: *ev}
		}
		if err := unfinished(b.provider, stream.Err(), completed); err != nil {
			b.logger.Error(ctx, "bridge: chat completions responses stream error",
				logging.Field{Key: "error", Value: convert.LogMessage(err)},
			)
			ch <- inferencegw.ResponsesStreamResult{Err: convert.MapOpenAIError(b.provider, err)}
		}
	}()

	return ch, nil
}
