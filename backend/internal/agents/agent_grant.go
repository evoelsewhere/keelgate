package agents

import (
	"context"
	"errors"
	"fmt"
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
