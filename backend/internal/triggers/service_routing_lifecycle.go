package triggers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// ErrCallerLacksScopes is returned when the caller creating or editing a routed
// trigger does not hold the decision model's scopes its grant would confer.
var ErrCallerLacksScopes = errors.New("caller does not hold the scopes this routed trigger would be granted")

// MissingScopesError lists the scopes the caller lacks. It matches
// ErrCallerLacksScopes under errors.Is.
type MissingScopesError struct {
	Scopes []string
	// Says is what the scopes are for, where that is not the grant of a trigger.
	Says string
}

func (e *MissingScopesError) Error() string {
	return cmp.Or(e.Says, ErrCallerLacksScopes.Error()) + ": " + strings.Join(e.Scopes, ", ")
}

func (e *MissingScopesError) Is(target error) bool { return target == ErrCallerLacksScopes }

// RoutingCandidate is an agent type as the routing step of the trigger wizard
// lists it. Reason explains why a non-runnable agent cannot be a candidate.
type RoutingCandidate struct {
	ID           string `json:"id"`
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	IdentityMode string `json:"identity_mode,omitempty"`
	Runnable     bool   `json:"runnable"`
	// FactoryID is the factory the agent is in, "" for General. The candidates of a trigger are of one factory.
	FactoryID string `json:"factory_id"`
	Reason    string `json:"reason,omitempty"`
}

// delegatedCandidateReason is shown for a delegated agent, which no trigger may start (ADR Decision 18).
const delegatedCandidateReason = "delegated agents act for the person who runs them, so a trigger cannot start them"

// cannotRunCandidateReason is shown for an agent the caller may not run.
const cannotRunCandidateReason = "you cannot run this agent"

// RoutingCandidates lists the tenant's agent types the caller may read, each
// marked runnable when keelgate-agents reports can_run for the caller and it is
// not delegated. The caller's own token reads them.
func (s *TriggerService) RoutingCandidates(ctx context.Context) ([]RoutingCandidate, error) {
	types, err := s.agents.ListAgentTypes(ctx, callerOf(ctx))
	if err != nil {
		return nil, fmt.Errorf("list agent types: %w", err)
	}
	out := make([]RoutingCandidate, 0, len(types))
	for _, at := range types {
		c := RoutingCandidate{ID: at.ID, Slug: at.Slug, Name: at.Name, Description: at.Description, IdentityMode: at.IdentityMode, FactoryID: at.FactoryID}
		switch {
		case at.IdentityMode == agentsclient.IdentityModeDelegated:
			c.Reason = delegatedCandidateReason
		case !at.CanRun:
			c.Reason = cannotRunCandidateReason
		default:
			c.Runnable = true
		}
		out = append(out, c)
	}
	return out, nil
}

// resolveRouting validates a routing object and resolves every candidate
// with bind. The fallback is a candidate, so it is covered.
func resolveRouting(ctx context.Context, raw *RoutingConfig, bind binder) (*RoutingConfig, error) {
	r, err := normalizeRouting(raw)
	if err != nil {
		return nil, err
	}
	r.candidateSlugs = make(map[string]string, len(r.Candidates))
	r.factories = map[string]bool{}
	for _, id := range r.Candidates {
		at, err := bind(ctx, id)
		if err != nil {
			return nil, err
		}
		r.candidateSlugs[id] = at.Slug
		if !r.factories[at.FactoryID] {
			r.factories[at.FactoryID] = true
			r.limits = append(r.limits, at.FactoryLimit)
		}
	}
	return r, nil
}

// oneFactory refuses a choice among agents of several factories. A trigger that crosses factories already may lose candidates
// and stay as it is, so that an edit of something else is not refused: before is what it chooses among now.
func (r *RoutingConfig) oneFactory(before *RoutingConfig) error {
	if len(r.factories) < 2 {
		return nil
	}
	if before != nil && !slices.ContainsFunc(r.Candidates, func(id string) bool { return !slices.Contains(before.Candidates, id) }) {
		return nil
	}
	return errRoutingFactories
}

// applyTargetUpdate gives the trigger the target the request names, and the
// grant that target needs. Its results are those of applyRoutingUpdate.
func (s *TriggerService) applyTargetUpdate(ctx context.Context, t *Trigger, claims *token.PlatformClaims, req UpdateTriggerRequest, checkCaller bool) (replaced bool, oldGrant *string, err error) {
	if req.AgentTypeID != nil {
		return s.applyAgentUpdate(ctx, t, *req.AgentTypeID)
	}
	return s.applyRoutingUpdate(ctx, t, claims, req.Routing, checkCaller)
}

// applyAgentUpdate points the trigger at one agent, which the caller must be
// able to run, and replaces the grant when it is not already that agent's.
func (s *TriggerService) applyAgentUpdate(ctx context.Context, t *Trigger, agentTypeID string) (replaced bool, oldGrant *string, err error) {
	at, err := s.callerBinder(t.TenantID)(ctx, strings.TrimSpace(agentTypeID))
	if err != nil {
		return false, nil, err
	}
	principal, _, err := s.grantPrincipal(ctx, t)
	if err != nil {
		return false, nil, err
	}
	t.TargetKind, t.AgentTypeID, t.AgentSlug, t.Routing = TargetKindAgent, at.ID, at.Slug, nil
	if err = s.checkLimits(ctx, t, at.FactoryLimit); err != nil {
		return false, nil, err
	}
	return s.replaceGrant(ctx, t, principal, triggerRunScopes(at.Slug))
}

// applyRoutingUpdate applies a routing replacement, which turns a trigger of
// one agent into a routed one, and replaces the grant when the scopes it holds differ from routedGrantScopes
// (ADR Decision 16). The stored grant is read from policy-service, so a grant
// written before a scope was added is replaced by any update, not only one that
// changes the candidates or the model. When the update changes what runs or when (checkCaller), the caller must
// also hold the decision model's scopes (ADR Decision 17); the candidates'
// can_run is checked before this, or as a replacement resolves them. replaced
// reports a new grant on t; oldGrant is the one it replaces, deleted once the
// row is stored. A trigger that is not routed and gets no routing is left alone.
func (s *TriggerService) applyRoutingUpdate(ctx context.Context, t *Trigger, claims *token.PlatformClaims, raw *RoutingConfig, checkCaller bool) (replaced bool, oldGrant *string, err error) {
	// A sourceless trigger only accepts a disable, which needs no source and no new grant.
	if (t.TargetKind != TargetKindRouted && raw == nil) || t.SourceMissing {
		return false, nil, nil
	}
	if t.Routing == nil && raw == nil {
		return false, nil, errNoRouting
	}
	t.TargetKind, t.AgentTypeID, t.AgentSlug = TargetKindRouted, "", ""
	stored := t.Routing
	principal, err := s.applyRouting(ctx, t, raw)
	if err != nil {
		return false, nil, err
	}
	if raw != nil {
		if err = s.resolveRouter(ctx, raw.Router, t.Routing, stored); err != nil {
			return false, nil, err
		}
	}
	// A change of the limits alone can leave too little room for several agents.
	if err = restrictRouting(t); err != nil {
		return false, nil, err
	}
	scopes, err := routedGrantScopes(t.Routing)
	if err != nil {
		return false, nil, err
	}
	if checkCaller {
		if err = s.authorizeCaller(ctx, claims, routedCallerScopes(t.Routing)); err != nil {
			return false, nil, err
		}
	}
	return s.replaceGrant(ctx, t, principal, scopes)
}

// replaceGrant gives the trigger a grant of exactly the given scopes, unless
// the stored one is that already.
func (s *TriggerService) replaceGrant(ctx context.Context, t *Trigger, principal string, scopes []string) (replaced bool, oldGrant *string, err error) {
	current, err := s.grantHolds(ctx, t.GrantID, scopes)
	if err != nil {
		return false, nil, err
	}
	if current {
		return false, nil, nil
	}
	grantID, err := s.policy.CreateGrant(ctx, t.TenantID, string(token.PrincipalTypeService), principal, scopes, nil, false)
	if err != nil {
		return false, nil, grantCreateError(err, t.Routing, t.AgentSlug)
	}
	oldGrant, t.GrantID = t.GrantID, &grantID
	return true, oldGrant, nil
}

// grantPrincipal is the principal the trigger's grant belongs to: a webhook
// trigger's source's, returned with the source's provider, or the trigger's own.
func (s *TriggerService) grantPrincipal(ctx context.Context, t *Trigger) (principal, provider string, err error) {
	if t.Kind != KindWebhook {
		return t.PrincipalID, "", nil
	}
	src, err := s.repo.GetSource(ctx, t.TenantID, t.SourceID)
	if err != nil {
		return "", "", err
	}
	return src.PrincipalID, src.Provider, nil
}

// applyRouting resolves a routing replacement onto t and returns the principal
// its grant belongs to.
func (s *TriggerService) applyRouting(ctx context.Context, t *Trigger, raw *RoutingConfig) (principal string, err error) {
	principal, provider, err := s.grantPrincipal(ctx, t)
	if err != nil || raw == nil {
		return principal, err
	}
	before := t.Routing
	if t.Routing, err = resolveRouting(ctx, raw, s.callerBinder(t.TenantID)); err != nil {
		return "", err
	}
	if err = t.Routing.oneFactory(before); err != nil {
		return "", err
	}
	if err = s.checkLimits(ctx, t, t.Routing.limits...); err != nil {
		return "", err
	}
	// A chat trigger's join key reads only chat and meta fields.
	if provider != "" {
		if err = validateChatTrigger(s.registry, provider, *t); err != nil {
			return "", err
		}
	}
	return principal, nil
}

// grantHolds reports whether the stored grant holds exactly the given scopes.
// A trigger without a grant, or whose grant is gone, holds nothing.
func (s *TriggerService) grantHolds(ctx context.Context, grantID *string, scopes []string) (bool, error) {
	if grantID == nil {
		return false, nil
	}
	g, err := s.policy.GetGrant(ctx, *grantID)
	if errors.Is(err, policyclient.ErrGrantNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read trigger grant: %w", err)
	}
	return sameScopes(g.Scopes, scopes), nil
}

// authorizeCaller fails unless the caller holds every given scope, listing the ones missing.
func (s *TriggerService) authorizeCaller(ctx context.Context, claims *token.PlatformClaims, scopes []string) error {
	missing, err := missingScopes(ctx, s.eval, claims, scopes)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return &MissingScopesError{Scopes: missing}
	}
	return nil
}

// missingScopes evaluates each scope against the caller's claims with the
// in-process policy evaluator and returns the ones it denies. It fails closed:
// no claims deny every scope, and a missing evaluator or an evaluation error
// is an error.
func missingScopes(ctx context.Context, eval scopeChecker, claims *token.PlatformClaims, scopes []string) ([]string, error) {
	if claims == nil {
		return scopes, nil
	}
	if eval == nil {
		return nil, fmt.Errorf("%w: no policy evaluator configured", ErrCallerLacksScopes)
	}
	var missing []string
	for _, scope := range scopes {
		in := scopeCheckInput(scope)
		in.Claims, in.Delegation = claims, policy.DelegationFromContext(ctx)
		res, err := eval.Check(ctx, in)
		if err != nil {
			return nil, fmt.Errorf("evaluate %s: %w", scope, err)
		}
		if !res.Allow {
			missing = append(missing, scope)
		}
	}
	return missing, nil
}

// scopeCheckInput splits a scope into the resource type, path and action the
// evaluator checks: agents:runs:coder:write is resource agents, path
// [runs coder], action write.
func scopeCheckInput(scope string) policy.CheckInput {
	parts := strings.Split(scope, ":")
	return policy.CheckInput{
		ResourceType: parts[0],
		PathSegments: parts[1 : len(parts)-1],
		Action:       parts[len(parts)-1],
	}
}

// grantCreateError turns a scope the policy service does not know into a
// validation error. On a routed trigger it can be the decision model's use
// scope, which is the one value the caller names freely. An agent's run scopes
// are registered once it is ready. An unknown run scope of the bound
// agent or of a candidate means that agent is still provisioning.
func grantCreateError(err error, r *RoutingConfig, agentSlug string) error {
	var vocab *policyclient.ScopeNotInVocabularyError
	if !errors.As(err, &vocab) {
		return fmt.Errorf("create trigger grant: %w", err)
	}
	if r != nil {
		if modelScope, scopeErr := modelUseScope(r.Model); scopeErr == nil && modelScope == vocab.Scope {
			return fmt.Errorf("%w: routing.model %q is not a model in this tenant's catalog", ErrValidation, r.Model)
		}
	}
	slugs := []string{agentSlug}
	if r != nil {
		slugs = slices.Collect(maps.Values(r.candidateSlugs))
	}
	for _, slug := range slugs {
		if slug != "" && slices.Contains(triggerRunScopes(slug), vocab.Scope) {
			return fmt.Errorf("%w: %q; retry once the agent is ready", ErrAgentProvisioning, slug)
		}
	}
	return fmt.Errorf("%w: %w", ErrValidation, err)
}
