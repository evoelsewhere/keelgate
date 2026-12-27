package triggers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// Export returns the trigger with the id as its resource. It names agents by their slugs, and an integration instead of the
// source that it owns.
func (s *TriggerService) Export(ctx context.Context, tenantID, id string) (declarative.Exported, error) {
	t, err := s.storedItem(ctx, tenantID, id)
	if err != nil {
		return declarative.Exported{}, err
	}
	return s.exported(ctx, t)
}

func (s *TriggerService) storedItem(ctx context.Context, tenantID, id string) (*Trigger, error) {
	t, err := s.repo.GetTrigger(ctx, tenantID, id)
	if errors.Is(err, ErrTriggerNotFound) {
		return nil, declarative.ErrNoItem
	}
	return t, err
}

func (s *TriggerService) exported(ctx context.Context, t *Trigger) (declarative.Exported, error) {
	out := declarative.Exported{Name: t.Name}
	if out.Unsaid = unsaidOf(t); out.Unsaid != "" {
		return out, nil
	}
	spec := triggerSpec(t)
	if t.Kind == KindWebhook {
		src, err := s.repo.GetSource(ctx, t.TenantID, t.SourceID)
		if err != nil {
			return declarative.Exported{}, err
		}
		if spec.Integration = src.Integration; src.Integration == "" {
			spec.Source = src.Name
		}
	}
	// A file that said that the trigger is off would turn it off again with each sync. Whether it is on is up to the console.
	raw, err := json.Marshal(struct {
		v1alpha1.TriggerSpec
		Enabled *bool `json:"enabled,omitempty"`
	}{TriggerSpec: spec})
	if err != nil {
		return declarative.Exported{}, fmt.Errorf("encode the spec of trigger %q: %w", t.Name, err)
	}
	out.Spec, out.State = raw, declarative.StateOf(t.Name, raw)
	return out, nil
}

// Change returns the trigger as its resource is and as it would be after the update that the change holds. It checks what an
// import would refuse, and not whether a caller may do it: nothing is written, and whoever merges the change decides.
func (s *TriggerService) Change(ctx context.Context, tenantID, id string, change declarative.Change) (declarative.Changed, error) {
	t, err := s.storedItem(ctx, tenantID, id)
	if err != nil {
		return declarative.Changed{}, err
	}
	var out declarative.Changed
	if out.Before, err = s.exported(ctx, t); err != nil {
		return declarative.Changed{}, err
	}
	var req UpdateTriggerRequest
	if err = json.Unmarshal(change.Request, &req); err != nil {
		return declarative.Changed{Problem: "the change is not an update of a trigger: " + err.Error()}, nil
	}
	err = s.changeForFile(ctx, t, req, change.Agents)
	if errors.Is(err, ErrValidation) {
		return declarative.Changed{Problem: err.Error()}, nil
	}
	if err != nil {
		return declarative.Changed{}, err
	}
	out.After, err = s.exported(ctx, t)
	out.Problem = cmp.Or(out.Before.Unsaid, out.After.Unsaid)
	return out, err
}

// changeForFile applies the update to t. agents are the slugs of the agents that it may name, by id.
func (s *TriggerService) changeForFile(ctx context.Context, t *Trigger, req UpdateTriggerRequest, agents map[string]string) error {
	switch {
	case req.Name != nil && strings.TrimSpace(*req.Name) != t.Name:
		return fmt.Errorf("%w: the name is what the repository knows this trigger by. Rename it there", ErrValidation)
	case req.Enabled != nil && *req.Enabled != t.Enabled:
		return fmt.Errorf("%w: a trigger is turned on and off here, without a change of its file", ErrValidation)
	case req.FactoryID != nil:
		return fmt.Errorf("%w: a trigger of a repository stays in its factory", ErrValidation)
	}
	if err := checkRetarget(t, req); err != nil {
		return err
	}
	applyTriggerEdits(t, req)
	if err := applyAdmissionUpdate(t, req); err != nil {
		return err
	}
	if err := applyKindConfigUpdate(t, req); err != nil {
		return err
	}
	if err := s.applyKindUpdate(ctx, t, req); err != nil {
		return err
	}
	bind := func(_ context.Context, id string) (*agentsclient.AgentType, error) {
		slug, ok := agents[id]
		if !ok {
			return nil, fmt.Errorf("%w: a trigger of a repository starts agents of the same repository only", ErrValidation)
		}
		return &agentsclient.AgentType{ID: id, TenantID: t.TenantID, Slug: slug}, nil
	}
	return s.retargetForFile(ctx, t, req, bind)
}

// retargetForFile applies a new agent, routing or message.
func (s *TriggerService) retargetForFile(ctx context.Context, t *Trigger, req UpdateTriggerRequest, bind binder) (err error) {
	switch {
	case req.AgentTypeID != nil:
		at, bindErr := bind(ctx, strings.TrimSpace(*req.AgentTypeID))
		if bindErr != nil {
			return bindErr
		}
		t.TargetKind, t.AgentTypeID, t.AgentSlug, t.Routing = TargetKindAgent, at.ID, at.Slug, nil
	case req.Routing != nil:
		stored := t.Routing
		if t.Routing, err = resolveRouting(ctx, req.Routing, bind); err != nil {
			return err
		}
		if t.Routing.Router == "" && stored != nil && stored.Model == t.Routing.Model {
			t.Routing.Router = stored.Router
		}
		t.TargetKind, t.AgentTypeID, t.AgentSlug, t.Routing.Router = TargetKindRouted, "", "", t.Routing.routerKind()
	case req.Message != nil:
		t.Message, err = s.messages.resolve(t.TenantID, *req.Message)
		return err
	}
	return restrictRouting(t)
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

// triggerSpec is the way back from triggerRequest, without the source and whether it is on. What has its default is left out.
func triggerSpec(t *Trigger) v1alpha1.TriggerSpec {
	spec := v1alpha1.TriggerSpec{
		Kind: t.Kind, EventType: t.EventType, Match: t.MatchCondition, MatchContains: t.MatchContains, AlertOver: t.AlertOver,
		IgnoreOwnRuns: t.IgnoreOwnRuns, Agent: t.AgentSlug, PromptTemplate: t.PromptTemplate, IdleTimeoutSecs: t.IdleTimeout,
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
