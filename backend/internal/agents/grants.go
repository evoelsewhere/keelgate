package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"go.opentelemetry.io/otel/trace"

	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// openRunModels lists the models that an agent's runs that have not ended were started with.
type openRunModels interface {
	ListOpenRunModels(ctx context.Context, agentTypeID string) ([]string, error)
}

// grantManager reconciles the policy-service grant of each agent type. It owns no container: the Docker runtime and
// the grants are independent halves of provisioning an agent.
type grantManager struct {
	policyClient  *policyclient.Client
	scopeResolver *ScopeResolver
	openRuns      openRunModels
	logger        logging.Logger
}

// ensureAgentGrant reconciles the policy-service grant for this agent's principal
// toward exactly one grant containing at.EffectiveGrantScopes()
// (capability scopes + compiled egress scopes) and, when at.Budget is set,
// the desired budget assignment.
//
// Reconcile logic:
//   - Keep the first existing grant whose scopes (and, when a budget is
//     specified, budget) exactly match the desired state.
//   - Delete all other grants for this principal (duplicates + stale state).
//   - If no matching grant was kept, create one, carrying the desired budget,
//     or preserving the previous grant's budget when none was specified.
//
// Budget semantics: at.Budget == nil means "leave the budget as it is";
// at.Budget with both limits zero means "remove the budget". Budget changes
// recreate the grant (the agent path holds platform:grants:write, not
// platform:budgets:write); per-grant attribution counters restart, while
// enforcement counters (principal/tenant/run) are unaffected.
//
// This handles first-time provisioning, scope and budget updates, and
// deduplication in a single idempotent call.
// Skipped silently when policyClient is nil (local dev without policy service).
func (g *grantManager) ensureAgentGrant(ctx context.Context, at AgentType) error {
	if g.policyClient == nil {
		return nil
	}
	principalID := token.AgentPrincipalID(at.TenantID, at.Slug)
	grantTenantID := at.TenantID

	ctx, span := agentsTracer.Start(observability.WithTenant(ctx, at.TenantID), "agents.grantManager.ensureAgentGrant",
		trace.WithAttributes(observability.PrincipalIDKey.String(principalID)))
	defer span.End()

	existing, err := g.policyClient.ListGrants(ctx, grantTenantID, "AGENT", principalID)
	if err != nil {
		observability.RecordFailure(span, err, errSpanListAgentGrants)
		return fmt.Errorf("list agent grants for %s: %w", principalID, err)
	}

	effectiveScopes, err := g.desiredScopes(ctx, at)
	if err != nil {
		observability.RecordFailure(span, err, errSpanResolveEffectiveScopes)
		return fmt.Errorf("resolve effective scopes for %s: %w", principalID, err)
	}

	// The delegation_required marker mirrors the agent's identity mode: a
	// delegated agent's grant is a ceiling, never a standing entitlement
	// (delegated-agent-identity ADR, Decision 2). Reconciled like scopes; a
	// grant whose marker drifted from the identity mode is stale and replaced.
	delegationRequired := at.IsDelegated()

	// Walk existing grants: keep the first whose SCOPES and delegation marker
	// match (budget is reconciled separately); the rest are stale. Remember the
	// kept grant's budget so an unspecified desired budget survives.
	var keepID string
	var keptBudget *policyclient.BudgetAssignment
	var stale []policyclient.Grant
	for _, gr := range existing {
		if keepID == "" && grantMatchesDesired(gr, effectiveScopes, delegationRequired) {
			keepID = gr.ID
			keptBudget = gr.Budget
			continue
		}
		stale = append(stale, gr)
	}

	// No scope-matching grant: create one before deleting the stale ones, so a
	// refused create leaves the agent its previous authorization. It carries the
	// desired budget or, when unspecified, the budget of a grant it replaces.
	if keepID == "" {
		createBudget := clientBudget(at.Budget)
		if at.Budget == nil {
			createBudget = firstBudget(existing)
		}
		if _, err := g.policyClient.CreateGrant(ctx, grantTenantID, "AGENT", principalID, effectiveScopes, createBudget, delegationRequired); err != nil {
			observability.RecordFailure(span, err, errSpanCreateAgentGrant)
			return fmt.Errorf("create agent grant for %s: %w", principalID, err)
		}
		g.logger.Info(ctx, "agent grant created",
			logging.Field{Key: "principal_id", Value: principalID},
			logging.Field{Key: "tenant_id", Value: grantTenantID},
		)
		return g.deleteStaleGrants(ctx, principalID, stale)
	}
	staleErr := g.deleteStaleGrants(ctx, principalID, stale)
	return errors.Join(staleErr, g.reconcileBudget(ctx, at, principalID, keepID, keptBudget))
}

// desiredScopes is the scope set the agent's grant must hold: the agent's capability scopes PLUS the egress scopes
// compiled from its connectivity posture, so egress survives every re-provision (a hand-added egress grant would be
// deleted as "stale"). When a scope resolver is wired it also folds in the referenced environment's
// egress/connectors and each connector's adapter-declared auto-egress; without one it falls back to the agent's own
// scopes. The models of the agent's open runs come on top.
func (g *grantManager) desiredScopes(ctx context.Context, at AgentType) ([]string, error) {
	scopes := at.EffectiveGrantScopes()
	if g.scopeResolver != nil {
		resolved, err := g.scopeResolver.EffectiveScopes(ctx, at)
		if err != nil {
			return nil, err
		}
		scopes = resolved
	}
	return g.withOpenRunModels(ctx, at, scopes)
}

// unknownScopes returns the scopes of the agent's grant that no service has registered. With no policy client there
// are none.
func (g *grantManager) unknownScopes(ctx context.Context, at AgentType) ([]string, error) {
	if g.policyClient == nil {
		return nil, nil
	}
	scopes, err := g.desiredScopes(ctx, at)
	if err != nil {
		return nil, err
	}
	return g.policyClient.UnknownScopes(ctx, scopes)
}

// withOpenRunModels adds the model scopes of the agent's open runs, so that a run keeps the model it was started
// with until it ends. An agent whose inference scopes are not those of its model had them named by a person, and
// keeps exactly those.
func (g *grantManager) withOpenRunModels(ctx context.Context, at AgentType, scopes []string) ([]string, error) {
	if g.openRuns == nil || !scopeSetsEqual(inferenceScopes(at.GrantScopes), deriveInferenceScopes(at.model())) {
		return scopes, nil
	}
	models, err := g.openRuns.ListOpenRunModels(ctx, at.ID)
	if err != nil {
		return nil, fmt.Errorf("list the models of open runs: %w", err)
	}
	for _, model := range models {
		for _, scope := range deriveInferenceScopes(model) {
			if !slices.Contains(scopes, scope) {
				scopes = append(scopes, scope)
			}
		}
	}
	return scopes, nil
}

// reconcileBudget brings the budget of the grant the agent keeps to the desired one.
func (g *grantManager) reconcileBudget(ctx context.Context, at AgentType, principalID, keepID string, keptBudget *policyclient.BudgetAssignment) error {
	// A scope-matching grant exists: reconcile only the budget, in place. This
	// avoids a delete+create window that would briefly leave the agent with no
	// authorization, and preserves the grant ID (and its attribution counters).
	// at.Budget == nil means "leave budget unchanged".
	if at.Budget != nil && !budgetMatches(at.Budget, keptBudget) {
		if err := g.policyClient.UpdateGrantBudget(ctx, keepID, clientBudget(at.Budget)); err != nil {
			observability.RecordFailure(trace.SpanFromContext(ctx), err, errSpanUpdateAgentGrantBudget)
			return fmt.Errorf("update agent grant budget for %s: %w", principalID, err)
		}
		g.logger.Info(ctx, "agent grant budget updated",
			logging.Field{Key: "principal_id", Value: principalID},
			logging.Field{Key: "grant_id", Value: keepID},
		)
		return nil
	}
	g.logger.Debug(ctx, "agent grant up to date",
		logging.Field{Key: "principal_id", Value: principalID},
		logging.Field{Key: "grant_id", Value: keepID},
	)
	return nil
}

// deleteStaleGrants removes the grants a reconcile replaced. It tries every one
// and reports each it could not remove: until then the agent holds what that
// grant holds.
func (g *grantManager) deleteStaleGrants(ctx context.Context, principalID string, stale []policyclient.Grant) error {
	var errs []error
	for _, gr := range stale {
		err := g.policyClient.DeleteGrant(ctx, gr.ID)
		if errors.Is(err, policyclient.ErrGrantNotFound) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("delete stale agent grant %s of %s: %w", gr.ID, principalID, err))
			continue
		}
		g.logger.Info(ctx, "stale agent grant deleted",
			logging.Field{Key: "grant_id", Value: gr.ID},
			logging.Field{Key: "principal_id", Value: principalID},
		)
	}
	err := errors.Join(errs...)
	if err != nil {
		observability.RecordFailure(trace.SpanFromContext(ctx), err, errSpanDeleteStaleAgentGrant)
	}
	return err
}

// grantMatchesDesired reports whether an existing grant already reflects the
// desired state: the exact scope set and the delegation_required marker
// matching the agent's identity mode. A grant whose marker drifted is stale
// and gets replaced, exactly like a scope drift.
func grantMatchesDesired(g policyclient.Grant, scopes []string, delegationRequired bool) bool {
	return scopeSetsEqual(g.Scopes, scopes) && g.DelegationRequired == delegationRequired
}

// firstBudget returns the budget of the first grant carrying one, or nil.
func firstBudget(grants []policyclient.Grant) *policyclient.BudgetAssignment {
	for _, g := range grants {
		if g.Budget != nil {
			return g.Budget
		}
	}
	return nil
}

// getAgentBudget returns the budget currently carried by the agent's grant,
// or nil when no grant or budget exists. Used to enrich agent type reads:
// the grant is the source of truth for budget configuration.
func (g *grantManager) getAgentBudget(ctx context.Context, at AgentType) (*AgentBudget, error) {
	if g.policyClient == nil {
		return nil, nil
	}
	grants, err := g.policyClient.ListGrants(ctx, at.TenantID, "AGENT", token.AgentPrincipalID(at.TenantID, at.Slug))
	if err != nil {
		return nil, fmt.Errorf("list agent grants: %w", err)
	}
	for _, gr := range grants {
		if gr.Budget != nil {
			return &AgentBudget{
				LimitUSD:       gr.Budget.LimitUSD,
				ResetCadence:   gr.Budget.ResetCadence,
				PerRunLimitUSD: gr.Budget.PerRunLimitUSD,
			}, nil
		}
	}
	return nil, nil
}

// clientBudget converts the desired AgentBudget to the policy client shape.
// Returns nil for "no budget" (nil input or both limits zero).
func clientBudget(b *AgentBudget) *policyclient.BudgetAssignment {
	if b == nil || (b.LimitUSD <= 0 && b.PerRunLimitUSD <= 0) {
		return nil
	}
	cadence := b.ResetCadence
	if cadence == "" {
		cadence = "monthly"
	}
	return &policyclient.BudgetAssignment{
		LimitUSD:       b.LimitUSD,
		ResetCadence:   cadence,
		PerRunLimitUSD: b.PerRunLimitUSD,
	}
}

// budgetMatches reports whether an existing grant's budget satisfies the
// desired agent budget. A nil desired budget matches anything (unspecified);
// a zero desired budget matches only grants with no budget.
func budgetMatches(desired *AgentBudget, actual *policyclient.BudgetAssignment) bool {
	if desired == nil {
		return true
	}
	want := clientBudget(desired)
	if want == nil || actual == nil {
		return want == nil && actual == nil
	}
	return want.LimitUSD == actual.LimitUSD &&
		want.ResetCadence == actual.ResetCadence &&
		want.PerRunLimitUSD == actual.PerRunLimitUSD
}

// scopeSetsEqual returns true when a and b contain the same elements (order-independent).
func scopeSetsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	have := make(map[string]struct{}, len(a))
	for _, s := range a {
		have[s] = struct{}{}
	}
	for _, s := range b {
		if _, ok := have[s]; !ok {
			return false
		}
	}
	return true
}

// deleteAgentGrant removes all policy-service grants for this agent's
// principal. Best-effort: a failure is logged. It does nothing when the
// policy client is unavailable.
func (g *grantManager) deleteAgentGrant(ctx context.Context, at AgentType) {
	if g.policyClient == nil {
		return
	}
	principalID := token.AgentPrincipalID(at.TenantID, at.Slug)
	grants, err := g.policyClient.ListGrants(ctx, at.TenantID, "AGENT", principalID)
	if err != nil {
		g.logger.Warn(ctx, "list agent grants failed; grant may be orphaned",
			logging.Field{Key: "principal_id", Value: principalID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return
	}
	for _, gr := range grants {
		if err := g.policyClient.DeleteGrant(ctx, gr.ID); err != nil {
			g.logger.Warn(ctx, "delete agent grant failed",
				logging.Field{Key: "grant_id", Value: gr.ID},
				logging.Field{Key: "error", Value: err.Error()},
			)
		}
	}
}
