package inferencegw

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
)

// Reasoning is what one provider model takes as a reasoning effort.
type Reasoning struct {
	// Efforts are the levels the model takes, lowest first. None means the
	// model takes no effort.
	Efforts []Effort
	// AskAdaptiveThinking is set for a model that thinks only when a request
	// asks for adaptive thinking.
	AskAdaptiveThinking bool
}

// Effort is one level of the platform's effort vocabulary.
type Effort = effort.Level

// ReasoningFor names the efforts of a provider's model. catalog is what the
// model catalog lists for it: nil when the catalog has no entry, empty when the
// entry takes none. A Claude model is decided by its family and version first,
// because a new one is used before the catalog has it.
func ReasoningFor(modelID string, catalog []Effort) Reasoning {
	id := strings.ToLower(modelID)
	if r, ok := claudeReasoning(id); ok {
		return r
	}
	if catalog != nil {
		return Reasoning{Efforts: catalog}
	}
	if openAIReasoningModel.MatchString(id) {
		return Reasoning{Efforts: []Effort{effort.Low, effort.Medium, effort.High}}
	}
	return Reasoning{}
}

// openAIReasoningModel matches gpt-5 and later and the o-series, bare or behind
// a vendor prefix such as "openai." or "openai/".
var openAIReasoningModel = regexp.MustCompile(`(?:^|[./])(?:gpt-(?:[5-9]|[1-9]\d)|o[1-9])(?:$|[-.@:])`)

// claudeModel reads the family and version of a Claude model id behind any
// prefix or suffix. A date after the major version is not a minor version.
var claudeModel = regexp.MustCompile(`claude-(opus|sonnet|haiku|fable|mythos)-(\d+)(?:[-.](\d{1,2}))?(?:$|[^0-9])`)

// claudeBeforeFamilies matches the ids that put the version first, such as
// claude-3-5-sonnet.
var claudeBeforeFamilies = regexp.MustCompile(`claude-(?:\d|instant|v\d)`)

// claudeReasoning follows the tables of platform.claude.com, "Effort" and the
// thinking configuration. It reports false for an id it cannot read.
func claudeReasoning(id string) (Reasoning, bool) {
	all := []Effort{effort.Low, effort.Medium, effort.High, effort.XHigh, effort.Max}
	noXHigh := []Effort{effort.Low, effort.Medium, effort.High, effort.Max}

	if strings.Contains(id, "claude-mythos-preview") {
		return Reasoning{Efforts: noXHigh}, true
	}
	m := claudeModel.FindStringSubmatch(id)
	if m == nil {
		return Reasoning{}, claudeBeforeFamilies.MatchString(id)
	}
	major, _ := strconv.Atoi(m[2])
	minor, _ := strconv.Atoi(m[3])
	version := major*100 + minor

	switch m[1] {
	case "opus":
		switch {
		case version >= 500:
			return Reasoning{Efforts: all}, true
		case version >= 407:
			return Reasoning{Efforts: all, AskAdaptiveThinking: true}, true
		case version == 406:
			return Reasoning{Efforts: noXHigh, AskAdaptiveThinking: true}, true
		case version == 405:
			return Reasoning{Efforts: []Effort{effort.Low, effort.Medium, effort.High}}, true
		}
	case "sonnet":
		switch {
		case version >= 500:
			return Reasoning{Efforts: all}, true
		case version >= 406:
			return Reasoning{Efforts: noXHigh, AskAdaptiveThinking: true}, true
		}
	case "haiku":
		if version >= 505 {
			return Reasoning{Efforts: all}, true
		}
	default: // fable, mythos
		if version >= 500 {
			return Reasoning{Efforts: all}, true
		}
	}
	return Reasoning{}, true
}

// Fit is the level a translated request sends for requested: the highest level
// of the model that is not above it, or else the model's lowest. It reports
// false when no effort is to be sent: the model takes none, or requested is
// empty, "none" or unknown. "minimal" counts as low.
func (r Reasoning) Fit(requested string) (Effort, bool) {
	if requested == "minimal" {
		requested = string(effort.Low)
	}
	want := effort.Rank(Effort(requested))
	if want < 0 || len(r.Efforts) == 0 {
		return "", false
	}
	fit := r.Efforts[0]
	for _, e := range r.Efforts {
		if effort.Rank(e) <= want {
			fit = e
		}
	}
	return fit, true
}

// commonEfforts are the levels that every list takes, lowest first.
func commonEfforts(lists [][]Effort) []Effort {
	if len(lists) == 0 {
		return nil
	}
	var out []Effort
	for _, e := range lists[0] {
		if !slices.ContainsFunc(lists[1:], func(l []Effort) bool { return !slices.Contains(l, e) }) {
			out = append(out, e)
		}
	}
	return out
}

type reasoningKey struct{}

type targetReasoning struct {
	modelID   string
	reasoning Reasoning
}

// ContextWithReasoning carries what the routed model takes to the connector
// that translates the request: only the gateway reads the model catalog.
func ContextWithReasoning(ctx context.Context, modelID string, r Reasoning) context.Context {
	return context.WithValue(ctx, reasoningKey{}, targetReasoning{modelID: modelID, reasoning: r})
}

// ReasoningFromContext is what modelID takes, from the gateway when it set it
// for this model, or else from the model's name alone.
func ReasoningFromContext(ctx context.Context, modelID string) Reasoning {
	if t, ok := ctx.Value(reasoningKey{}).(targetReasoning); ok && t.modelID == modelID {
		return t.reasoning
	}
	return ReasoningFor(modelID, nil)
}
