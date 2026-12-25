package agents

import (
	"context"
	"errors"
	"fmt"
	"strings"

	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
)

// ErrGrantNotWritten means the policy service did not take the grant of an edit, so the edit was not saved.
var ErrGrantNotWritten = errors.New("agent grant was not written")

// grantLocker holds the lock under which an agent's configuration and its grant change. Every write of a grant runs
// under it and reads the agent inside it, so an older copy of an agent never overwrites the grant of a newer one.
type grantLocker interface {
	// WithGrantLock runs fn holding the agent's grant lock, waiting for it. Calls made with fn's ctx join its
	// transaction. It is not the agent lock. A caller that takes both takes the agent lock first.
	WithGrantLock(ctx context.Context, agentTypeID string, fn func(ctx context.Context) error) error
}

// grantAgents reads an agent under its grant lock.
type grantAgents interface {
	grantLocker
	GetAgentType(ctx context.Context, id string) (*AgentType, error)
}

// withLiveAgent runs write holding the agent's grant lock, on the agent as it is saved. An agent that is being
// deleted, or was deleted, gets no write.
func withLiveAgent(ctx context.Context, agents grantAgents, id string, write func(context.Context, AgentType) error) error {
	return agents.WithGrantLock(ctx, id, func(ctx context.Context) error {
		at, err := agents.GetAgentType(ctx, id)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the agent of a grant write: %w", err)
		}
		if at.State == AgentTypeStateDeleting {
			return nil
		}
		return write(ctx, *at)
	})
}

// ErrUnknownScope is an agent write that names a scope no service has registered.
var ErrUnknownScope = errors.New("unknown scope")

// unknownScopesError names them. It also matches the policy service's refusal, which a declared write waits out.
type unknownScopesError struct{ scopes []string }

func (e *unknownScopesError) Error() string {
	return ErrUnknownScope.Error() + ": " + strings.Join(e.scopes, ", ")
}

func (e *unknownScopesError) Is(target error) bool {
	return target == ErrUnknownScope || target == policyclient.ErrScopeNotInVocabulary
}

// checkScopes refuses an agent whose grant the policy service would refuse.
func (s *AgentTypeService) checkScopes(ctx context.Context, at AgentType) error {
	unknown, err := s.runtime.UnknownScopes(ctx, at)
	if err != nil {
		return fmt.Errorf("%w: check the scopes: %w", ErrGrantNotWritten, err)
	}
	var refused []string
	for _, scope := range unknown {
		soon, err := s.registeredSoon(ctx, at, scope)
		if err != nil {
			return err
		}
		if !soon {
			refused = append(refused, scope)
		}
	}
	if len(refused) > 0 {
		return &unknownScopesError{scopes: refused}
	}
	return nil
}

// agentOfScope returns the slug in a scope on one agent, as agentScopes of cmd/keelgate-agents registers them.
func agentOfScope(scope string) (string, bool) {
	parts := strings.Split(scope, ":")
	if len(parts) != 4 || parts[0] != "agents" || validateAgentSlug(parts[2]) != nil {
		return "", false
	}
	switch parts[1] + ":" + parts[3] {
	case "types:read", "runs:read", "runs:write", "usage:read":
		return parts[2], true
	}
	return "", false
}

// registeredSoon reports a scope on one agent that is registered a moment after that agent is made: the agent itself,
// or one made just before. A declared write may name an agent that the same apply makes next.
func (s *AgentTypeService) registeredSoon(ctx context.Context, at AgentType, scope string) (bool, error) {
	slug, ok := agentOfScope(scope)
	if !ok {
		return false, nil
	}
	if _, declared := declaredFromContext(ctx); declared || slug == at.Slug {
		return true, nil
	}
	_, err := s.repo.GetAgentTypeBySlug(ctx, at.TenantID, slug)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look up the agent of scope %s: %w", scope, err)
	}
	return true, nil
}
