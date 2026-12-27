package triggers

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// Who sees which trigger.
//
// triggers:read covers every trigger. Below it there is triggers:agents:<slug>:read for those that start one agent and
// triggers:factories:<id>:read for those that start none and name a factory. Nobody is given these by hand: the scopes of a
// factory carry them (agentScopes in cmd/keelgate-agents). A trigger that starts several agents is seen by whoever may see
// it for one of them, as it is in the factory of each.

// scopePaths are the paths below triggers and trigger that reach t.
func (t *Trigger) scopePaths() [][]string {
	switch {
	case t.TargetKind == TargetKindMessage:
		if t.FactoryID == "" {
			return nil
		}
		return [][]string{{"factories", t.FactoryID}}
	case t.Routing != nil:
		var out [][]string
		for _, slug := range slices.Sorted(maps.Values(t.Routing.candidateSlugs)) {
			out = append(out, []string{"agents", slug})
		}
		return out
	case t.AgentSlug != "":
		return [][]string{{"agents", t.AgentSlug}}
	}
	return nil
}

// canReadAll reports whether the caller holds triggers:read.
func (c *Controller) canReadAll(ctx context.Context) (bool, error) {
	missing, err := missingScopes(ctx, c.eval, claimsFromCtx(ctx), []string{"triggers:read"})
	return len(missing) == 0, err
}

// visible returns those of the triggers that the caller may see.
func (c *Controller) visible(ctx context.Context, triggers []Trigger) ([]Trigger, error) {
	all, err := c.canReadAll(ctx)
	if err != nil || all {
		return triggers, err
	}
	claims := claimsFromCtx(ctx)
	var candidates []policy.Candidate
	for i := range triggers {
		t := &triggers[i]
		for _, path := range t.scopePaths() {
			candidates = append(candidates, policy.Candidate{ID: t.ID, PathSegments: path})
		}
	}
	if claims == nil || len(candidates) == 0 {
		return []Trigger{}, nil
	}
	allowed, err := c.eval.Query(ctx, policy.QueryInput{
		Claims: claims, Delegation: policy.DelegationFromContext(ctx), ResourceType: "triggers", Action: "read", Candidates: candidates,
	})
	if err != nil {
		return nil, fmt.Errorf("query the visible triggers: %w", err)
	}
	out := []Trigger{}
	for i := range triggers {
		if slices.Contains(allowed, triggers[i].ID) {
			out = append(out, triggers[i])
		}
	}
	return out, nil
}

// readTrigger returns one trigger, or ErrTriggerNotFound for one that the caller may not see.
func (c *Controller) readTrigger(ctx context.Context, id string) (*Trigger, error) {
	t, err := c.triggers.GetTrigger(ctx, tenantFromCtx(ctx), id)
	if err != nil {
		return nil, err
	}
	seen, err := c.visible(ctx, []Trigger{*t})
	if err != nil {
		return nil, err
	}
	if len(seen) == 0 {
		return nil, ErrTriggerNotFound
	}
	return t, nil
}

// visibleIDs returns the ids of the triggers that the caller may see, or nil when that is all of them.
func (c *Controller) visibleIDs(ctx context.Context) ([]string, error) {
	all, err := c.canReadAll(ctx)
	if err != nil || all {
		return nil, err
	}
	triggers, err := c.visibleTriggers(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(triggers))
	for i := range triggers {
		ids[i] = triggers[i].ID
	}
	return ids, nil
}

func (c *Controller) visibleTriggers(ctx context.Context) ([]Trigger, error) {
	triggers, err := c.triggers.ListTriggers(ctx, tenantFromCtx(ctx), "", "")
	if err != nil {
		return nil, err
	}
	return c.visible(ctx, triggers)
}

// visibleSources returns those of the sources that the caller may see: all, or those of the triggers they may see.
func (c *Controller) visibleSources(ctx context.Context, sources []WebhookSource) ([]WebhookSource, error) {
	all, err := c.canReadAll(ctx)
	if err != nil || all {
		return sources, err
	}
	triggers, err := c.visibleTriggers(ctx)
	if err != nil {
		return nil, err
	}
	out := []WebhookSource{}
	for _, src := range sources {
		if slices.ContainsFunc(triggers, func(t Trigger) bool { return t.SourceID == src.ID }) {
			out = append(out, src)
		}
	}
	return out, nil
}

// checkSource is ErrSourceNotFound for a source that the caller may not see.
func (c *Controller) checkSource(ctx context.Context, id string) error {
	seen, err := c.visibleSources(ctx, []WebhookSource{{ID: id}})
	if err == nil && len(seen) == 0 {
		return ErrSourceNotFound
	}
	return err
}

// checkDelivery is ErrDeliveryNotFound for a delivery that reached no trigger the caller may see, and else leaves out of it what
// is about the others.
func (c *Controller) checkDelivery(ctx context.Context, d *Delivery) error {
	ids, err := c.visibleIDs(ctx)
	if err != nil || ids == nil {
		return err
	}
	if !reached(d, ids) {
		return ErrDeliveryNotFound
	}
	keepTriggers(d, ids)
	return nil
}

// visibleDeliveryScope is deliveryScope within what the caller may see. seen are the triggers they may see, nil for all.
func (c *Controller) visibleDeliveryScope(ctx context.Context, triggerID, agentTypeID string) (ids, seen []string, err error) {
	if ids, err = c.deliveryScope(ctx, triggerID, agentTypeID); err != nil {
		return nil, nil, err
	}
	if seen, err = c.visibleIDs(ctx); err != nil || seen == nil {
		return ids, nil, err
	}
	if ids == nil {
		return seen, seen, nil
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !slices.Contains(seen, id) }), seen, nil
}

// keepTriggersOf is keepTriggers for each delivery. Without triggerIDs the caller may see every trigger.
func keepTriggersOf(deliveries []Delivery, triggerIDs []string) {
	if triggerIDs == nil {
		return
	}
	for i := range deliveries {
		keepTriggers(&deliveries[i], triggerIDs)
	}
}

func reached(d *Delivery, triggerIDs []string) bool {
	return (d.TriggerID != nil && slices.Contains(triggerIDs, *d.TriggerID)) ||
		slices.ContainsFunc(d.Runs, func(r DeliveryRun) bool { return slices.Contains(triggerIDs, r.TriggerID) })
}

// keepTriggers leaves in the delivery only what came of it for these triggers. One event can reach the triggers of several
// factories.
func keepTriggers(d *Delivery, triggerIDs []string) {
	d.Runs = slices.DeleteFunc(slices.Clone(d.Runs), func(r DeliveryRun) bool { return !slices.Contains(triggerIDs, r.TriggerID) })
	d.CoalesceKeys = slices.DeleteFunc(slices.Clone(d.CoalesceKeys), func(k DeliveryKey) bool { return !slices.Contains(triggerIDs, k.TriggerID) })
	if d.TriggerID == nil || slices.Contains(triggerIDs, *d.TriggerID) || len(d.Runs) == 0 {
		return
	}
	first := d.Runs[0]
	d.TriggerID, d.TriggerName, d.RunID, d.Error = &first.TriggerID, first.TriggerName, first.RunID, first.Error
}

// mayFire reports whether the caller holds trigger:agents:<slug>:fire for every agent that t can start.
func (c *Controller) mayFire(ctx context.Context, t *Trigger) (bool, error) {
	paths := t.scopePaths()
	if len(paths) == 0 || t.TargetKind == TargetKindMessage {
		return false, nil
	}
	for _, path := range paths {
		r, err := c.eval.Check(ctx, policy.CheckInput{
			Claims: claimsFromCtx(ctx), Delegation: policy.DelegationFromContext(ctx), ResourceType: "trigger", PathSegments: path, Action: "fire",
		})
		if err != nil {
			return false, fmt.Errorf("evaluate the fire scope of an agent: %w", err)
		}
		if !r.Allow {
			return false, nil
		}
	}
	return true, nil
}
