package agents

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// The limit of a factory: what its agents may use, beside what their maker holds, and what its runs may cost in a month.
//
// It is checked where an agent is saved, a sync from a repository included, and again where a run starts. So a limit that was
// made narrower, and an environment that brings more than before, stop the agents that are over it and none of the others.

// factoryLimits reads the limits of factories.
type factoryLimits interface {
	// FactoryLimit returns the limit of the factory, nil for none.
	FactoryLimit(ctx context.Context, tenantID, factoryID string) (*policy.FactoryLimit, error)
	// FactoryAtBudget returns a *FactoryBudgetError when the runs of the factory have cost this month what they may.
	FactoryAtBudget(ctx context.Context, tenantID, factoryID string) error
}

// FactoryBudgetError refuses a run of a factory whose runs have cost this month what they may. It names the limit and not the
// cost, as whoever reads it may not see every run of the factory.
type FactoryBudgetError struct{ LimitUSD float64 }

func (e *FactoryBudgetError) Error() string {
	return fmt.Sprintf("the runs of this factory have reached its limit of $%.2f for this month. Who manages the factory can raise it", e.LimitUSD)
}

// factoryOfAgent is the id of the factory whose limit bounds the agent, "" for General, which has none. An agent that an import
// is about to create names no factory yet, and its resource names the import.
func factoryOfAgent(at AgentType) string {
	if id := declarative.ImportOf(at.ResourceUID); id != "" {
		return id
	}
	return factoryColumn(at.FactoryID)
}

// checkFactoryLimit is a policy.ErrFactoryLimit when the agent, resolved by r, would use something its factory does not allow.
// more are scopes that it would hold beside its own.
func checkFactoryLimit(ctx context.Context, limits factoryLimits, at AgentType, r *ScopeResolver, more ...string) error {
	id := factoryOfAgent(at)
	if limits == nil || id == "" {
		return nil
	}
	limit, err := limits.FactoryLimit(ctx, at.TenantID, id)
	if err != nil || !limit.Limits() {
		return err
	}
	over, err := overLimit(ctx, limit, at, r, more...)
	if err != nil {
		return err
	}
	if len(over) > 0 {
		return policy.FactoryLimitError(over)
	}
	return nil
}

func overLimit(ctx context.Context, limit *policy.FactoryLimit, at AgentType, r *ScopeResolver, more ...string) ([]string, error) {
	if r == nil {
		r = &ScopeResolver{}
	}
	scopes, err := r.EffectiveScopes(ctx, at)
	if err != nil {
		return nil, fmt.Errorf("resolve agent scopes: %w", err)
	}
	for _, scope := range at.GrantScopes {
		// A person typed it, so it follows no connection. The proxy opens the host all the same.
		if isConnectorEgress(scope) {
			more = append(more, strings.TrimSuffix(scope, "connector")+"connect")
		}
	}
	return limit.Over(append(scopes, more...)), nil
}

// SetFactoryLimits installs the limits that bound the agents of factories.
func (s *AgentTypeService) SetFactoryLimits(l factoryLimits) { s.limits = l }

// SetFactoryLimits installs the limits that bound the runs of factories.
func (s *RunService) SetFactoryLimits(l factoryLimits) { s.limits = l }

// checkFactoryLimits holds a run that is about to start, or to go on with a message, to the limit of its agent's factory. model
// is one that it uses beside those of the agent. The hidden agent of a comparison is held to the limit of the agent it tries.
func (s *RunService) checkFactoryLimits(ctx context.Context, at AgentType, model string) error {
	if s.limits == nil {
		return nil
	}
	if at.TrialOf != "" {
		tried, err := s.atRepo.GetAgentType(ctx, at.TrialOf)
		if err != nil {
			return fmt.Errorf("get the agent that a trial is of: %w", err)
		}
		at.FactoryID = factoryOfAgent(*tried)
	}
	var more []string
	if model != "" {
		more = deriveInferenceScopes(model)
	}
	if err := checkFactoryLimit(ctx, s.limits, at, s.resolver, more...); err != nil {
		return err
	}
	return s.checkFactoryBudget(ctx, at)
}

// checkFactoryBudget is a *FactoryBudgetError when the factory of the agent has cost this month what it may.
func (s *RunService) checkFactoryBudget(ctx context.Context, at AgentType) error {
	if id := factoryOfAgent(at); s.limits != nil && id != "" {
		return s.limits.FactoryAtBudget(ctx, at.TenantID, id)
	}
	return nil
}

// refusedByFactory fails a run whose factory came to its limit while the run waited in the queue, and reports whether the start
// ends here.
func (s *RunService) refusedByFactory(ctx context.Context, span trace.Span, run Run, claimedAt time.Time, at AgentType) bool {
	model := ""
	if run.modelChoice == choiceModel {
		model = run.ModelID
	}
	err := s.checkFactoryLimits(ctx, at, model)
	switch {
	case err == nil:
		return false
	case atFactoryLimit(err):
		s.failStart(ctx, span, err, run.ID, RunStatePending, notStarted(err))
	default:
		s.chargeStart(ctx, span, run, claimedAt, RunStatePending, err, "The limit of the run's factory could not be checked.")
	}
	return true
}

// notStarted says to people why the limit of a factory kept a run from its start.
func notStarted(err error) string { return "Not started: " + err.Error() + "." }

// atFactoryLimit reports a run refused by the limit of its factory.
func atFactoryLimit(err error) bool {
	_, budget := errors.AsType[*FactoryBudgetError](err)
	return budget || errors.Is(err, policy.ErrFactoryLimit)
}

// tenantAgents lists the live agents of a tenant, the hidden ones of comparisons left out.
type tenantAgents interface {
	ListAgentTypes(ctx context.Context, tenantID string) ([]AgentType, error)
}

// SetLimitedAgents installs what says which agents a limit stops.
func (s *FactoryService) SetLimitedAgents(agents tenantAgents, r *ScopeResolver) {
	s.agents, s.resolver = agents, r
}

// LimitedAgent is an agent that uses more than a limit allows.
type LimitedAgent struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
	// Over says in words what it uses beyond the limit.
	Over []string `json:"over"`
}

// FactoryLimitState is the limit of a factory with what it means now.
type FactoryLimitState struct {
	// Limit is nil for none.
	Limit *policy.FactoryLimit `json:"limit"`
	// MonthUSD is what the runs of the factory have cost since the month began.
	MonthUSD float64 `json:"month_usd"`
	// Stopped are the agents over the limit. No run of theirs starts until they are changed.
	Stopped []LimitedAgent `json:"stopped"`
}

// FactoryLimitWrite is the body of PUT /api/v1/factories/{id}/limit.
type FactoryLimitWrite struct {
	// Limit takes the place of the one there is. null removes it.
	Limit *policy.FactoryLimit `json:"limit"`
	// StopAgents agrees that the agents which are over the limit start no run until they are changed.
	StopAgents bool `json:"stop_agents,omitempty"`
}

// limitStopsError refuses a limit that would stop agents, until the caller agrees.
type limitStopsError struct{ agents []LimitedAgent }

func (e *limitStopsError) Error() string {
	return "agents of this factory use more than the limit allows. Change them first, or agree that they are stopped"
}

var (
	errInvalidLimit = errors.New("invalid limit")
	errLimitGeneral = errors.New("the factory General has no limit. Move the agents into a factory of their own")
)

// Limit returns the limit of the factory, the cost of this month and the agents that are over it. Whoever sees the factory
// sees them.
func (s *FactoryService) Limit(ctx context.Context, tenantID, id string) (*FactoryLimitState, error) {
	f, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	return s.limitState(ctx, *f, f.Limit)
}

func (s *FactoryService) limitState(ctx context.Context, f Factory, limit *policy.FactoryLimit) (*FactoryLimitState, error) {
	out := &FactoryLimitState{Limit: limit}
	var err error
	if out.MonthUSD, err = s.store.FactoryMonthCost(ctx, f.TenantID, f.ID); err != nil {
		return nil, err
	}
	out.Stopped, err = s.overLimit(ctx, f, limit)
	return out, err
}

// overLimit returns the agents of the factory that use more than the limit allows, by name.
func (s *FactoryService) overLimit(ctx context.Context, f Factory, limit *policy.FactoryLimit) ([]LimitedAgent, error) {
	out := []LimitedAgent{}
	if !limit.Limits() {
		return out, nil
	}
	all, err := s.agents.ListAgentTypes(ctx, f.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list the agents of a factory: %w", err)
	}
	for _, at := range all {
		if factoryOfAgent(at) != f.ID {
			continue
		}
		over, err := overLimit(ctx, limit, at, s.resolver)
		if err != nil {
			return nil, err
		}
		if len(over) > 0 {
			out = append(out, LimitedAgent{ID: at.ID, Slug: at.Slug, Name: at.Name, Over: over})
		}
	}
	slices.SortFunc(out, func(a, b LimitedAgent) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// SetLimit sets or removes the limit of the factory, one from a repository included: who may merge there does not change it.
// A limit that would stop agents is a *limitStopsError until the caller agrees.
func (s *FactoryService) SetLimit(ctx context.Context, tenantID, id, by string, body FactoryLimitWrite) (*FactoryLimitState, error) {
	if err := s.writable(tenantID); err != nil {
		return nil, err
	}
	if err := s.authz.checkFactoryManage(ctx, id); err != nil {
		return nil, err
	}
	if id == GeneralFactory {
		return nil, errLimitGeneral
	}
	f, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	limit := body.Limit
	if limit != nil {
		if err = limit.Clean(); err != nil {
			return nil, fmt.Errorf("%w: %w", errInvalidLimit, err)
		}
	}
	if !limit.Limits() {
		limit = nil
	}
	state, err := s.limitState(ctx, *f, limit)
	if err != nil {
		return nil, err
	}
	if len(state.Stopped) > 0 && !body.StopAgents {
		return nil, &limitStopsError{agents: state.Stopped}
	}
	if err = s.store.SetFactoryLimit(ctx, *f, limit, by); err != nil {
		return nil, err
	}
	return state, nil
}
