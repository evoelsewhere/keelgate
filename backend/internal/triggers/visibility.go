package triggers

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// Who may do what with which trigger.
//
// triggers:read and triggers:write cover every trigger. Below them there is triggers:agents:<slug>:<action> for those that
// start one agent and triggers:factories:<id>:<action> for those that start none and name a factory, with the actions read,
// switch and write. Nobody is given these by hand: the scopes of a factory carry them (agentScopes in cmd/keelgate-agents).
//
// A trigger that starts several agents is in the factory of each. Whoever may see it for one of them sees it. To fire, switch
// or write it takes the right for all of them, since that reaches them all.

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

// visibleSources returns those of the sources that the caller may see: all of them for who may write some trigger, and else
// those of the triggers they may see.
func (c *Controller) visibleSources(ctx context.Context, sources []WebhookSource) ([]WebhookSource, error) {
	all, err := c.canReadAll(ctx)
	if err == nil && !all {
		// A new trigger can listen on any source, so its maker chooses among all.
		all, err = c.holdsSomewhere(ctx, "write")
	}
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
func (c *Controller) visibleDeliveryScope(ctx context.Context, triggerIDs []string, agentTypeID string) (ids, seen []string, err error) {
	if ids, err = c.deliveryScope(ctx, triggerIDs, agentTypeID); err != nil {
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
	if t.TargetKind == TargetKindMessage {
		return false, nil
	}
	return c.holdsAll(ctx, "trigger", t.scopePaths(), "fire")
}

// holdsAll reports whether the caller may do action by every path. Without a path only a scope over everything helps, which is
// asked for elsewhere.
func (c *Controller) holdsAll(ctx context.Context, resource string, paths [][]string, action string) (bool, error) {
	if c.eval == nil {
		return false, fmt.Errorf("%w: no policy evaluator configured", ErrCallerLacksScopes)
	}
	for _, path := range paths {
		r, err := c.eval.Check(ctx, policy.CheckInput{
			Claims: claimsFromCtx(ctx), Delegation: policy.DelegationFromContext(ctx), ResourceType: resource, PathSegments: path, Action: action,
		})
		if err != nil {
			return false, fmt.Errorf("evaluate the %s scope of a trigger: %w", action, err)
		}
		if !r.Allow {
			return false, nil
		}
	}
	return len(paths) > 0, nil
}

// holdsSomewhere reports whether the caller may do action with some trigger at least.
func (c *Controller) holdsSomewhere(ctx context.Context, action string) (bool, error) {
	claims := claimsFromCtx(ctx)
	if c.eval == nil || claims == nil {
		return false, nil
	}
	missing, err := missingScopes(ctx, c.eval, claims, []string{"triggers:" + action})
	if err != nil || len(missing) == 0 {
		return err == nil, err
	}
	// An agent that acts for a person takes the scope over all triggers: the list below would not count the bound of the person.
	if policy.DelegationFromContext(ctx) != nil {
		return false, nil
	}
	held, err := c.eval.Scopes(ctx, policy.ScopesInput{Claims: claims})
	if err != nil {
		return false, fmt.Errorf("read the scopes of the caller: %w", err)
	}
	return slices.ContainsFunc(held, func(scope string) bool { return policy.ScopeCovers("triggers:"+action, scope) }), nil
}

// requireSomewhere is a MissingScopesError for a caller who may do action with no trigger. It guards what is about triggers
// and names none.
func (c *Controller) requireSomewhere(ctx context.Context, action string) error {
	ok, err := c.holdsSomewhere(ctx, action)
	if err == nil && !ok {
		return &MissingScopesError{Scopes: []string{"triggers:" + action}, Says: "this takes a right on some triggers at least, such as"}
	}
	return err
}

// checkPaths is a MissingScopesError unless the caller holds triggers:write or, by every path, one of the actions. Without an
// action only triggers:write counts.
func (c *Controller) checkPaths(ctx context.Context, paths [][]string, actions ...string) error {
	missing, err := missingScopes(ctx, c.eval, claimsFromCtx(ctx), []string{"triggers:write"})
	if err != nil || len(missing) == 0 {
		return err
	}
	for _, action := range actions {
		if ok, err := c.holdsAll(ctx, "triggers", paths, action); err != nil || ok {
			return err
		}
	}
	return &MissingScopesError{Scopes: missing, Says: "you may not write this trigger. It takes the right in the factory of each agent it starts, or"}
}

// checkCreate holds a caller to what the new trigger reaches: every agent it can start, or the factory it names.
func (c *Controller) checkCreate(ctx context.Context, req CreateTriggerRequest) error {
	// Who may write every trigger needs no look at the agents.
	if c.checkPaths(ctx, nil) == nil {
		return nil
	}
	return c.checkPaths(ctx, c.triggers.requestedPaths(ctx, req.TargetKind == TargetKindMessage, req.FactoryID, req.AgentTypeID, req.Routing), "write")
}

// allowEdit returns what refuses an edit that the caller may not make of the stored trigger. To turn it on or off takes less
// than any other edit. A new target is held to the same as the target it replaces.
func (c *Controller) allowEdit(req UpdateTriggerRequest) mayWriteTrigger {
	actions := []string{"write"}
	if req.Enabled != nil && reflect.DeepEqual(req, UpdateTriggerRequest{Enabled: req.Enabled}) {
		actions = []string{"switch", "write"}
	}
	return func(ctx context.Context, stored *Trigger) error {
		if c.checkPaths(ctx, nil) == nil {
			return nil
		}
		if err := c.checkPaths(ctx, stored.scopePaths(), actions...); err != nil {
			return err
		}
		if !req.namesTarget() && req.FactoryID == nil {
			return nil
		}
		var agent, factory string
		if req.AgentTypeID != nil {
			agent = *req.AgentTypeID
		}
		if req.FactoryID != nil {
			factory = *req.FactoryID
		}
		return c.checkPaths(ctx, c.triggers.requestedPaths(ctx, !req.namesTarget(), factory, agent, req.Routing), "write")
	}
}

// requestedPaths are the paths of the target that a request names, as scopePaths has them for a stored trigger.
func (s *TriggerService) requestedPaths(ctx context.Context, message bool, factoryID, agentTypeID string, routing *RoutingConfig) [][]string {
	if message {
		if id := factoryColumn(factoryID); id != "" {
			return [][]string{{"factories", id}}
		}
		return nil
	}
	ids := []string{strings.TrimSpace(agentTypeID)}
	if routing != nil {
		ids = routing.Candidates
	}
	var out [][]string
	for _, id := range ids {
		at, err := s.agents.GetAgentType(ctx, callerOf(ctx), id)
		if err != nil {
			// What is wrong with the agent is said where the trigger is built. Here nobody holds a right on it.
			return nil
		}
		out = append(out, []string{"agents", at.Slug})
	}
	return out
}

// setAccess notes what the caller may do with the trigger. It only drives the UI: a refusal or an evaluator error reads as no.
func (c *Controller) setAccess(ctx context.Context, t *Trigger) {
	c.setCanFire(ctx, t)
	t.CanEdit = c.checkPaths(ctx, t.scopePaths(), "write") == nil
	t.CanSwitch = t.CanEdit || c.checkPaths(ctx, t.scopePaths(), "switch") == nil
}

// checkRedeliver holds a replay to the trigger it is for. One for every trigger that takes the event is for who may write them
// all.
func (c *Controller) checkRedeliver(ctx context.Context, triggerID string) error {
	var paths [][]string
	if triggerID != "" {
		t, err := c.readTrigger(ctx, triggerID)
		if err != nil {
			return err
		}
		paths = t.scopePaths()
	}
	return c.checkPaths(ctx, paths, "write")
}

// somewhere lets a caller through who may do action with some trigger.
func (c *Controller) somewhere(action string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := c.requireSomewhere(r.Context(), action); err != nil {
			c.writeServiceError(w, r, err)
			return
		}
		next(w, r)
	}
}
