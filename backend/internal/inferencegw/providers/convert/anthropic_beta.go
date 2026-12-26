package convert

import (
	anthropic "github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

const (
	anthropicBetaHeader = "anthropic-beta"
	// thinkingDisplayUpdates is the display value that returns the notes a
	// model writes between two tool calls. Claude Code asks for it.
	thinkingDisplayUpdates     = "updates"
	thinkingDisplayUpdatesBeta = "thinking-display-updates-2026-08-18"
)

// AnthropicBetaOptions names the beta a passed-through Messages request needs.
// The headers of a client do not reach the provider, and without this one the
// provider refuses the display value with a 400. The SDK moves the header to
// where Bedrock reads it.
func AnthropicBetaOptions(params *anthropic.MessageNewParams) []option.RequestOption {
	if adaptive := params.Thinking.OfAdaptive; adaptive != nil && adaptive.Display == thinkingDisplayUpdates {
		return []option.RequestOption{option.WithHeaderAdd(anthropicBetaHeader, thinkingDisplayUpdatesBeta)}
	}
	return nil
}
