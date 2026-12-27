package triggers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// Export returns the trigger with the id as its resource. It names agents by their slugs, and an integration instead of the
// source that it owns.
func (s *TriggerService) Export(ctx context.Context, tenantID, id string) (declarative.Exported, error) {
	t, err := s.repo.GetTrigger(ctx, tenantID, id)
	if errors.Is(err, ErrTriggerNotFound) {
		return declarative.Exported{}, declarative.ErrNoItem
	}
	if err != nil {
		return declarative.Exported{}, err
	}
	out := declarative.Exported{Name: t.Name}
	if out.Unsaid = unsaidOf(t); out.Unsaid != "" {
		return out, nil
	}
	spec := triggerSpec(t)
	if t.Kind == KindWebhook {
		src, srcErr := s.repo.GetSource(ctx, tenantID, t.SourceID)
		if srcErr != nil {
			return declarative.Exported{}, srcErr
		}
		if spec.Integration = src.Integration; src.Integration == "" {
			spec.Source = src.Name
		}
	}
	if out.Spec, err = json.Marshal(spec); err != nil {
		return declarative.Exported{}, fmt.Errorf("encode the spec of trigger %q: %w", t.Name, err)
	}
	return out, nil
}

// unsaidOf says why a file cannot hold the trigger, "" when it can.
func unsaidOf(t *Trigger) string {
	switch {
	case t.SourceMissing:
		return "Its source was deleted, so it never fires."
	case t.ScheduleConfig.command() != "":
		return "It runs a command before the agent starts, and an import may not bring a command."
	case t.Message != nil && t.Message.Channel != MessageSlack:
		return "It sends a message to a web address, which is a secret. A file can only name a Slack channel."
	}
	return ""
}

// triggerSpec is the way back from triggerRequest, without the source. What has its default is left out.
func triggerSpec(t *Trigger) v1alpha1.TriggerSpec {
	spec := v1alpha1.TriggerSpec{
		Kind: t.Kind, EventType: t.EventType, Match: t.MatchCondition, MatchContains: t.MatchContains, AlertOver: t.AlertOver,
		IgnoreOwnRuns: t.IgnoreOwnRuns, Agent: t.AgentSlug, PromptTemplate: t.PromptTemplate, IdleTimeoutSecs: t.IdleTimeout, Enabled: t.Enabled,
		MaxParallel:      unlessDefault(t.MaxParallel, defaultMaxParallel),
		Overflow:         unlessDefault(t.Overflow, DefaultOverflowForKind(t.Kind)),
		MaxQueueDepth:    unlessDefault(t.MaxQueueDepth, defaultMaxQueueDepth),
		TimeoutSeconds:   unlessDefault(t.TimeoutSeconds, defaultTimeoutSeconds),
		DedupeEnabled:    unlessDefault(t.DedupeEnabled, true),
		AutopauseEnabled: unlessDefault(t.AutopauseEnabled, true),
		RunAgainOnLoss:   unlessDefault(t.RunAgainOnLoss, false),
	}
	if t.Kind == KindEvent && t.IgnoreOwnRuns != nil && *t.IgnoreOwnRuns {
		spec.IgnoreOwnRuns = nil
	}
	if r := t.SenderRestriction; r != nil {
		spec.SenderRestriction = &v1alpha1.SenderRestriction{IDs: r.IDs, Roles: r.Roles}
	}
	if c := t.Coalesce; c != nil {
		spec.Coalesce = &v1alpha1.Coalesce{Key: c.Key, WindowSeconds: int32(c.WindowSeconds)} //nolint:gosec // At most 300.
	}
	if sc := t.ScheduleConfig; sc != nil {
		spec.Schedule = &v1alpha1.Schedule{CronExpression: sc.CronExpression, Timezone: cmp.Or(sc.Timezone, "UTC"), CatchUp: sc.CatchUp}
	}
	if m := t.ManualConfig; m != nil && len(m.Inputs) > 0 {
		spec.Manual = &v1alpha1.Manual{}
		for _, in := range m.Inputs {
			spec.Manual.Inputs = append(spec.Manual.Inputs, v1alpha1.ManualInput{
				Name: in.Name, Type: in.Type, Label: in.Label, Description: in.Description, Required: in.Required, Default: in.Default, Choices: in.Choices,
			})
		}
	}
	if m := t.Message; m != nil {
		spec.Message = &v1alpha1.Message{Slack: v1alpha1.SlackMessage{Integration: m.Integration, Channel: m.SlackChannel}}
	}
	if t.Routing != nil {
		spec.Routing = routingSpec(t.Routing)
	}
	return spec
}

func routingSpec(r *RoutingConfig) *v1alpha1.Routing {
	family, model, _ := strings.Cut(r.Model, "/")
	out := &v1alpha1.Routing{
		Model: v1alpha1.ModelRef{Family: family, Name: model}, Router: r.Router, Multiple: r.Multiple, Confidence: r.Confidence,
		JoinRuns: r.JoinRuns, JoinKey: r.JoinKey,
	}
	for _, id := range r.Candidates {
		out.Candidates = append(out.Candidates, r.candidateSlugs[id])
	}
	if r.FallbackAgentTypeID != nil {
		out.Fallback = r.candidateSlugs[*r.FallbackAgentTypeID]
	}
	return out
}

func unlessDefault[T comparable](v, standard T) *T {
	if v == standard {
		return nil
	}
	return &v
}
