package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// ErrForbidden is returned when the principal in context lacks the required
// scope for the requested action. Handlers translate this to either 403 or 404
// depending on whether the resource's existence is itself information that
// should not leak (see canRead).
var ErrForbidden = errors.New("forbidden")

// runStartDeniedError is ErrForbidden for a refused run start, carrying what
// the caller needs to request. It matches ErrForbidden under errors.Is, so
// every existing check keeps working. It names scopes only: never a tenant,
// a principal or another grant.
type runStartDeniedError struct {
	slug      string
	delegated bool
	deleted   bool
}

func (e *runStartDeniedError) Is(target error) bool { return target == ErrForbidden }

func (e *runStartDeniedError) Unwrap() error { return ErrForbidden }

// Message is the caller-facing text for the 403.
func (e *runStartDeniedError) Message() string {
	const base = "not permitted to start runs for this agent: requires the "
	const parent = "the parent agents:runs:write also covers it"
	switch {
	case e.deleted:
		return base + "agents:runs:write scope"
	case e.delegated:
		return base + "agents:runs:" + e.slug + ":write or agents:runs:delegated:write scope (" + parent + ")"
	default:
		return base + "agents:runs:" + e.slug + ":write scope (" + parent + ")"
	}
}

func (e *runStartDeniedError) Error() string { return "forbidden: " + e.Message() }

// ErrIdentityModeWriteForbidden is returned when the principal lacks the
// mode-qualified agent-type write scope (agents:types:{mode}:write) for the
// identity mode being created or mutated. Handlers map it to a 403 whose
// message names the missing scope and the identity model — unlike ErrForbidden
// it is never softened to a 404, because the write routes are
// authenticated-only at the route layer and the clear refusal is the point
// (delegated-agent-identity ADR, Decision 1).
var ErrIdentityModeWriteForbidden = errors.New("missing identity-mode write scope")

// authz is the thin authorization layer for keelgate-agents. It wraps the
// platform's policy.Evaluator so service-layer code can ask resource-shaped
// questions ("can this principal read this agent type?") without rebuilding
// CheckInput/QueryInput every time.
//
// All decisions are evaluated against the per-tenant OPA bundle resolved from
// the principal's claims — cross-tenant isolation is provided by bundle
// scoping in policy-service, not by encoding tenantID in path segments.
type Authz struct {
	eval policy.Evaluator
}

// NewAuthz constructs an authz wrapper. Callers must call eval.Start before
// the first request reaches handlers; bundle warmup is signaled via the
// readiness probe in cmd/keelgate-agents/main.go.
func NewAuthz(eval policy.Evaluator) *Authz { return &Authz{eval: eval} }

// ── Agent types ───────────────────────────────────────────────────────────────

// checkAgentType returns nil if the principal may perform action on the given
// agent type. Returns ErrForbidden on deny; non-policy errors (bundle not
// loaded, evaluator failure) propagate as wrapped errors.
//
// It is the check of a read. Agent-type WRITES are authorized by
// checkAgentTypeModeWrite, whose required scope is qualified by identity mode
// rather than slug.
func (a *Authz) checkAgentType(ctx context.Context, at AgentType) error {
	if owner, err := a.ownerAllowed(ctx, at); err != nil || owner {
		return err
	}
	r, err := a.eval.Check(ctx, policy.CheckInput{
		Claims:       claimsFromContext(ctx),
		Delegation:   policy.DelegationFromContext(ctx),
		ResourceType: "agents",
		PathSegments: []string{"types", at.Slug},
		Action:       "read",
	})
	if err != nil {
		return fmt.Errorf("authz check agent type: %w", err)
	}
	if !r.Allow {
		return ErrForbidden
	}
	return nil
}

// filterAgentTypes returns the subset of agent types the principal may "read":
// agents:types:<slug>:read, or the caller created the type.
// A single Query call evaluates all candidates against the per-tenant bundle.
//
// The input slice is mutated in place for efficiency (zero allocations on the
// happy path); callers must not reuse it after this call.
func (a *Authz) filterAgentTypes(ctx context.Context, ats []AgentType) ([]AgentType, error) {
	if len(ats) == 0 {
		return ats, nil
	}
	candidates := make([]policy.Candidate, len(ats))
	for i, at := range ats {
		candidates[i] = policy.Candidate{
			ID:           at.ID,
			PathSegments: []string{"types", at.Slug},
		}
	}
	allowed, err := a.eval.Query(ctx, policy.QueryInput{
		Claims:       claimsFromContext(ctx),
		Delegation:   policy.DelegationFromContext(ctx),
		ResourceType: "agents",
		Action:       "read",
		Candidates:   candidates,
	})
	if err != nil {
		return nil, fmt.Errorf("authz query agent types: %w", err)
	}
	set := stringSet(allowed)
	out := ats[:0]
	for _, at := range ats {
		_, ok := set[at.ID]
		if !ok {
			if ok, err = a.ownerAllowed(ctx, at); err != nil {
				return nil, err
			}
		}
		if ok {
			out = append(out, at)
		}
	}
	return out, nil
}

// checkAgentTypeModeWrite returns nil if the principal may write agent types
// of the given identity mode — required scope agents:types:{mode}:write, which
// the parent agents:types:write prefix-covers. The mode derives from the
// requested mode on create and from the STORED mode on update/delete: widening
// an autonomous agent's grants is the same act as creating it with them
// (delegated-agent-identity ADR, Decision 1).
func (a *Authz) checkAgentTypeModeWrite(ctx context.Context, mode IdentityMode) error {
	// A declared write has no caller. The files of `keelgate apply` are the authority, and an import has the scopes of the
	// person who approved it.
	if d, ok := declaredFromContext(ctx); ok {
		scope := "agents:types:" + string(mode) + ":write"
		if d.terms != nil && len(policy.Uncovered(d.terms.Ceiling, []string{scope})) > 0 {
			return fmt.Errorf("%w: the person who approved the import does not hold %s", ErrScopeCeiling, scope)
		}
		return nil
	}
	r, err := a.eval.Check(ctx, policy.CheckInput{
		Claims:       claimsFromContext(ctx),
		Delegation:   policy.DelegationFromContext(ctx),
		ResourceType: "agents",
		PathSegments: []string{"types", string(mode)},
		Action:       "write",
	})
	if err != nil {
		return fmt.Errorf("authz check agent type mode write: %w", err)
	}
	if !r.Allow {
		return fmt.Errorf("%w: %s agent types require the agents:types:%s:write scope (the parent agents:types:write also covers it); %s",
			ErrIdentityModeWriteForbidden, mode, mode, identityModeStakes(mode))
	}
	return nil
}

// checkAgentWrite returns nil if the principal may write the agent type: they may write agents of its mode, or those of its
// factory.
func (a *Authz) checkAgentWrite(ctx context.Context, at AgentType) error {
	return a.checkAgentWriteIn(ctx, at.IdentityMode.OrDefault(), at.FactoryID)
}

// checkAgentWriteIn is checkAgentWrite for an agent of the mode in the factory, "" for General. General belongs to nobody, so
// it takes the scope over all agents.
func (a *Authz) checkAgentWriteIn(ctx context.Context, mode IdentityMode, factoryID string) error {
	right := policy.FactoryDelegatedWrite
	if mode != IdentityModeDelegated {
		right = policy.FactoryAutonomousWrite
	}
	if d, ok := declaredFromContext(ctx); ok && d.terms != nil {
		// The factory of an import has the import's id.
		if id := declarative.ImportOf(d.resourceUID); id != "" && policy.AnyScopeCovers(d.terms.Ceiling, policy.FactoryScope(id, right)) {
			return nil
		}
	}
	err := a.checkAgentTypeModeWrite(ctx, mode)
	if !errors.Is(err, ErrIdentityModeWriteForbidden) || factoryID == "" || factoryID == GeneralFactory {
		return err
	}
	allowed, factoryErr := a.inFactory(ctx, factoryID, right)
	if factoryErr != nil {
		return factoryErr
	}
	if allowed {
		return nil
	}
	return fmt.Errorf("%w, or %s for this factory alone", err, policy.FactoryScope(factoryID, right))
}

// inFactory reports whether the principal holds the right in the factory.
func (a *Authz) inFactory(ctx context.Context, id, right string) (bool, error) {
	parts := strings.Split(right, ":")
	r, err := a.eval.Check(ctx, policy.CheckInput{
		Claims:       claimsFromContext(ctx),
		Delegation:   policy.DelegationFromContext(ctx),
		ResourceType: "factories",
		PathSegments: append([]string{id}, parts[:len(parts)-1]...),
		Action:       parts[len(parts)-1],
	})
	if err != nil {
		return false, fmt.Errorf("authz check factory: %w", err)
	}
	return r.Allow, nil
}

// heldScopes are the scopes of the principal, for what the UI offers. Checks ask the evaluator.
func (a *Authz) heldScopes(ctx context.Context) ([]string, error) {
	claims := claimsFromContext(ctx)
	if claims == nil {
		return nil, nil
	}
	held, err := a.eval.Scopes(ctx, policy.ScopesInput{Claims: claims})
	if err != nil {
		return nil, fmt.Errorf("authz read scopes: %w", err)
	}
	return held, nil
}

// checkFactoryManage returns nil if the principal may change the factory: they manage it, or may write agents of both identity
// modes everywhere. One mode is not enough, since a factory and its limit are about agents of either.
func (a *Authz) checkFactoryManage(ctx context.Context, id string) error {
	err := a.checkAgentTypeModeWrite(ctx, IdentityModeDelegated)
	if err == nil {
		err = a.checkAgentTypeModeWrite(ctx, IdentityModeAutonomous)
	}
	if !errors.Is(err, ErrIdentityModeWriteForbidden) {
		return err
	}
	allowed, factoryErr := a.inFactory(ctx, id, policy.FactoryManage)
	if factoryErr != nil {
		return factoryErr
	}
	if allowed {
		return nil
	}
	return err
}

// checkFactoryCreate returns nil if the principal may make a factory: they hold factories:create, or may write agents
// everywhere.
func (a *Authz) checkFactoryCreate(ctx context.Context) error {
	err := a.checkAnyAgentTypeWrite(ctx)
	if !errors.Is(err, ErrIdentityModeWriteForbidden) {
		return err
	}
	r, createErr := a.eval.Check(ctx, policy.CheckInput{
		Claims: claimsFromContext(ctx), Delegation: policy.DelegationFromContext(ctx), ResourceType: "factories", PathSegments: []string{}, Action: "create",
	})
	if createErr != nil {
		return fmt.Errorf("authz check factories: %w", createErr)
	}
	if r.Allow {
		return nil
	}
	return err
}

// checkDraftWrite returns nil if the principal may write some agent, everywhere or in one factory at least.
func (a *Authz) checkDraftWrite(ctx context.Context) error {
	err := a.checkAnyAgentTypeWrite(ctx)
	if !errors.Is(err, ErrIdentityModeWriteForbidden) {
		return err
	}
	held, scopesErr := a.heldScopes(ctx)
	if scopesErr != nil {
		return scopesErr
	}
	for _, scope := range held {
		id, right, ok := strings.Cut(strings.TrimPrefix(scope, "factories:"), ":")
		if ok && scope == policy.FactoryScope(id, right) && (right == policy.FactoryDelegatedWrite || right == policy.FactoryAutonomousWrite) {
			return nil
		}
	}
	return err
}

// identityModeStakes states, for a refusal message, what the identity model
// means for authority — why the scope tiers exist.
func identityModeStakes(mode IdentityMode) string {
	if mode == IdentityModeDelegated {
		return "a delegated agent is limited to each runner's own access, so this is the safe self-service tier"
	}
	return "an autonomous agent holds standing authority of its own, whoever starts it, so creating or changing one is the higher-privilege tier"
}

// checkAnyAgentTypeWrite returns nil if the principal may write agent types of
// at least one identity mode. Agent-type DRAFT writes ask for it, or for the same in one
// factory (checkDraftWrite): a draft is inert (no grant, no slug, no container) but
// drafting is only useful with create authority for some mode, and a
// delegated-only creator must be able to use the builder.
func (a *Authz) checkAnyAgentTypeWrite(ctx context.Context) error {
	var lastErr error
	for _, mode := range []IdentityMode{IdentityModeDelegated, IdentityModeAutonomous} {
		err := a.checkAgentTypeModeWrite(ctx, mode)
		if err == nil {
			return nil
		}
		if !errors.Is(err, ErrIdentityModeWriteForbidden) {
			return err
		}
		lastErr = err
	}
	if lastErr != nil {
		return fmt.Errorf("%w: drafting agent types requires agents:types:delegated:write or agents:types:autonomous:write (the parent agents:types:write covers both)",
			ErrIdentityModeWriteForbidden)
	}
	return nil
}

// ── Factories ────────────────────────────────────────────────────────────────

// visibleFactories returns those of the tenant's factories that the principal may see: all of them with agents:types:read,
// which shows every agent anyway, and else those of factories:<id>:read. General has no scope of its own: its id is the same
// in every tenant, and so would the scope be.
func (a *Authz) visibleFactories(ctx context.Context, all []Factory) ([]Factory, error) {
	r, err := a.eval.Check(ctx, policy.CheckInput{
		Claims:       claimsFromContext(ctx),
		Delegation:   policy.DelegationFromContext(ctx),
		ResourceType: "agents",
		PathSegments: []string{"types"},
		Action:       "read",
	})
	if err != nil {
		return nil, fmt.Errorf("authz check agent types: %w", err)
	}
	if r.Allow {
		return all, nil
	}
	var candidates []policy.Candidate
	for _, f := range all {
		if !f.General {
			candidates = append(candidates, policy.Candidate{ID: f.ID, PathSegments: []string{f.ID}})
		}
	}
	if len(candidates) == 0 {
		return []Factory{}, nil
	}
	allowed, err := a.eval.Query(ctx, policy.QueryInput{
		Claims:       claimsFromContext(ctx),
		Delegation:   policy.DelegationFromContext(ctx),
		ResourceType: "factories",
		Action:       "read",
		Candidates:   candidates,
	})
	if err != nil {
		return nil, fmt.Errorf("authz query factories: %w", err)
	}
	return slices.DeleteFunc(slices.Clone(all), func(f Factory) bool { return !slices.Contains(allowed, f.ID) }), nil
}

// ── Runs ──────────────────────────────────────────────────────────────────────

// checkRun returns nil if the principal may perform action on runs of the agent type.
// Run scopes are keyed by agent slug, not run ID. The type's creator passes for both actions.
func (a *Authz) checkRun(ctx context.Context, at AgentType, action string) error {
	if owner, err := a.ownerAllowed(ctx, at); err != nil || owner {
		return err
	}
	if at.IsDeleted() {
		// A per-agent scope names a slug that a newer agent may now hold.
		return a.checkTenantRuns(ctx, action)
	}
	allowed, err := policy.AgentRunAllowed(ctx, a.eval, at.Slug, at.IsDelegated(), action)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

// checkTenantRuns returns nil if the principal holds agents:runs:<action>, which covers the runs of every agent of the
// tenant, deleted ones included.
func (a *Authz) checkTenantRuns(ctx context.Context, action string) error {
	r, err := a.eval.Check(ctx, policy.CheckInput{
		Claims:       claimsFromContext(ctx),
		Delegation:   policy.DelegationFromContext(ctx),
		ResourceType: "agents",
		PathSegments: []string{"runs"},
		Action:       action,
	})
	if err != nil {
		return fmt.Errorf("authz check the runs of the tenant: %w", err)
	}
	if !r.Allow {
		return ErrForbidden
	}
	return nil
}

// runScopeSegments is the scope path for the agent type's runs. A deleted agent has no per-slug path.
func runScopeSegments(at AgentType) []string {
	if at.IsDeleted() {
		return []string{"runs"}
	}
	return []string{"runs", at.Slug}
}

// canReadDelegatedRuns reports whether the principal holds agents:delegated:read.
func (a *Authz) canReadDelegatedRuns(ctx context.Context) (bool, error) {
	r, err := a.eval.Check(ctx, policy.CheckInput{
		Claims:       claimsFromContext(ctx),
		Delegation:   policy.DelegationFromContext(ctx),
		ResourceType: "agents",
		PathSegments: []string{"delegated"},
		Action:       "read",
	})
	if err != nil {
		return false, fmt.Errorf("authz check delegated runs: %w", err)
	}
	return r.Allow, nil
}

// readableRunAgentTypes returns the IDs of the agent types in ats whose runs the
// principal may read: agents:runs:<slug>:read, or the caller created the type.
// A deleted agent's runs need the tenant-wide agents:runs:read.
func (a *Authz) readableRunAgentTypes(ctx context.Context, ats []AgentType) ([]string, error) {
	if len(ats) == 0 {
		return nil, nil
	}
	candidates := make([]policy.Candidate, len(ats))
	for i, at := range ats {
		candidates[i] = policy.Candidate{ID: at.ID, PathSegments: runScopeSegments(at)}
	}
	allowed, err := a.eval.Query(ctx, policy.QueryInput{
		Claims:       claimsFromContext(ctx),
		Delegation:   policy.DelegationFromContext(ctx),
		ResourceType: "agents",
		Action:       "read",
		Candidates:   candidates,
	})
	if err != nil {
		return nil, fmt.Errorf("authz query runs: %w", err)
	}
	set := stringSet(allowed)
	for _, at := range ats {
		if _, ok := set[at.ID]; ok {
			continue
		}
		owner, err := a.ownerAllowed(ctx, at)
		if err != nil {
			return nil, err
		}
		if owner {
			allowed = append(allowed, at.ID)
		}
	}
	return allowed, nil
}

// ownerAllowed reports whether a person (HUMAN or PAT) created the agent type and
// may still write it. The scope keeps owner access
// revocable through policy and bounded by a PAT's scopes.
func (a *Authz) ownerAllowed(ctx context.Context, at AgentType) (bool, error) {
	claims := claimsFromContext(ctx)
	if claims == nil || claims.Subject == "" || at.CreatedBy != claims.Subject || at.TenantID != claims.Keelgate.TenantID {
		return false, nil
	}
	if pt := claims.Keelgate.PrincipalType; pt != token.PrincipalTypeHuman && pt != token.PrincipalTypePAT {
		return false, nil
	}
	err := a.checkAgentWrite(ctx, at)
	if errors.Is(err, ErrIdentityModeWriteForbidden) {
		return false, nil
	}
	return err == nil, err
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// claimsFromContext is a small adapter around token.ClaimsFromContext that
// returns nil rather than (nil, false). Callers downstream (policy.Evaluator)
// tolerate nil claims by failing closed.
func claimsFromContext(ctx context.Context) *token.PlatformClaims {
	c, _ := token.ClaimsFromContext(ctx)
	return c
}

// tenantFromContext returns the tenant ID from the verified platform claims,
// or "" if the context carries no claims. Used by services that still need a
// tenant value to scope repository queries (e.g. ListAgentTypes) — the value
// comes from claims, never from request body or query string. A declared write
// carries the tenant the resource's namespace maps to.
func tenantFromContext(ctx context.Context) string {
	if d, ok := declaredFromContext(ctx); ok {
		return d.tenantID
	}
	c, ok := token.ClaimsFromContext(ctx)
	if !ok {
		return ""
	}
	return c.Keelgate.TenantID
}

func stringSet(in []string) map[string]struct{} {
	out := make(map[string]struct{}, len(in))
	for _, s := range in {
		out[s] = struct{}{}
	}
	return out
}
