package convert

import (
	"context"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/packages/param"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
)

// applyAnthropicEffort carries the effort of a translated request into p, as
// far as the model takes it.
//
// A client of another API sends no thinking blocks back, so a later turn of a
// tool loop holds an assistant tool_use without one. Adaptive thinking accepts
// that; a token budget does not, so none is ever set.
func applyAnthropicEffort(ctx context.Context, p *anthropic.MessageNewParams, requested string) {
	reasoning := inferencegw.ReasoningFromContext(ctx, p.Model)
	e, ok := reasoning.Fit(requested)
	if !ok {
		return
	}
	p.OutputConfig.Effort = anthropic.OutputConfigEffort(e)
	// Claude refuses thinking next to a forced tool choice.
	if !reasoning.AskAdaptiveThinking || p.ToolChoice.OfTool != nil || p.ToolChoice.OfAny != nil {
		return
	}
	p.Thinking = anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{}}
	// And a sampling setting other than the default next to thinking.
	p.Temperature = param.Opt[float64]{}
	p.TopP = param.Opt[float64]{}
}
