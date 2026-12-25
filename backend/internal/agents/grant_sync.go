package agents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// grantSyncInterval is how often the grant of every agent is compared with its configuration.
const grantSyncInterval = time.Minute

// grantSyncLister lists the agents of every tenant that the grant sync works on.
type grantSyncLister interface {
	activeAgentTypeLister
	ListProvisioningAgentTypes(ctx context.Context) ([]AgentType, error)
	ListDeletingAgentTypes(ctx context.Context) ([]AgentType, error)
}

// StartGrantSync brings the grants to the agents' configuration each minute, until ctx ends. It corrects what no
// edit does: a grant write that failed, a connection registered later, a policy service that lost a grant. It also
// finishes the creations and the deletions a restart interrupted.
func (s *AgentTypeService) StartGrantSync(ctx context.Context, lister grantSyncLister) {
	ticker := time.NewTicker(grantSyncInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.syncGrants(ctx, lister)
		}
	}
}

// syncGrants is one pass. A failure for one agent is logged and the pass goes on to the next.
func (s *AgentTypeService) syncGrants(ctx context.Context, lister grantSyncLister) {
	active, err := lister.ListActiveAgentTypes(ctx)
	if err != nil {
		s.logger.Error(ctx, "list agent types to sync grants failed", logging.Field{Key: "error", Value: err.Error()})
	}
	for _, at := range active {
		if syncErr := s.syncGrant(ctx, at.ID); syncErr != nil {
			s.logger.Warn(ctx, "sync agent grant failed",
				logging.Field{Key: "agent_type_id", Value: at.ID},
				logging.Field{Key: "error", Value: syncErr.Error()},
			)
		}
	}

	provisioning, err := lister.ListProvisioningAgentTypes(ctx)
	if err != nil {
		s.logger.Error(ctx, "list agent types in provisioning failed", logging.Field{Key: "error", Value: err.Error()})
	}
	for _, at := range provisioning {
		// A younger one has its creation running in this process.
		if !at.CreatedAt.Before(s.started) {
			continue
		}
		if finishErr := s.finishCreation(ctx, at.ID); finishErr != nil {
			s.logger.Warn(ctx, "finish an interrupted agent creation failed",
				logging.Field{Key: "agent_type_id", Value: at.ID},
				logging.Field{Key: "error", Value: finishErr.Error()},
			)
		}
	}

	deleting, err := lister.ListDeletingAgentTypes(ctx)
	if err != nil {
		s.logger.Error(ctx, "list agent types in deletion failed", logging.Field{Key: "error", Value: err.Error()})
	}
	for _, at := range deleting {
		// A deletion that moved to deleting from this process after it started has its request running here. Its
		// steps are left to that request.
		if !at.UpdatedAt.Before(s.started) {
			continue
		}
		if finishErr := s.finishInterruptedDeletion(ctx, at.ID); finishErr != nil {
			s.logger.Warn(ctx, "finish an interrupted agent deletion failed",
				logging.Field{Key: "agent_type_id", Value: at.ID},
				logging.Field{Key: "error", Value: finishErr.Error()},
			)
		}
	}
}

// syncGrant brings the agent's grant to its saved configuration. It writes nothing when nothing differs.
func (s *AgentTypeService) syncGrant(ctx context.Context, agentID string) error {
	return withLiveAgent(ctx, s.repo, agentID, s.runtime.EnsureAgentGrant)
}

// finishCreation provisions an agent whose creation a restart interrupted and makes it active. A failure leaves
// the agent for the next pass: it is not deleted, as the policy service may still be starting.
func (s *AgentTypeService) finishCreation(ctx context.Context, agentID string) error {
	activated := false
	err := s.repo.WithGrantLock(ctx, agentID, func(ctx context.Context) error {
		at, err := s.repo.GetAgentType(ctx, agentID)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the agent: %w", err)
		}
		if at.State != AgentTypeStateProvisioning {
			return nil
		}
		if err := s.runtime.ProvisionAgentType(ctx, s.withCreationBudget(ctx, *at, at.CreationBudget)); err != nil {
			return fmt.Errorf("provision: %w", err)
		}
		if err := s.repo.SetAgentTypeState(ctx, agentID, AgentTypeStateProvisioning, AgentTypeStateActive); err != nil {
			return fmt.Errorf("set active: %w", err)
		}
		activated = true
		return nil
	})
	// After the lock's transaction, so that the scaler reads the agent as active.
	if err == nil && activated && s.hook != nil {
		s.hook()
	}
	return err
}
