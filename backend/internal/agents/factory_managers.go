package agents

import (
	"context"
	"fmt"
	"time"

	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// managerWait bounds the wait for a new grant to reach this service. The page of the new factory would else say that there is
// no such factory.
const managerWait = 5 * time.Second

// FactoryManagers gives whoever makes a factory the role manager in it.
type FactoryManagers struct {
	// publish declares the scopes of the factory, without which no grant can name them.
	publish func(context.Context) error
	grants  interface {
		CreateGrant(ctx context.Context, tenantID, principalType, principalID string, scopes []string, budget *policyclient.BudgetAssignment, delegationRequired bool) (string, error)
	}
	eval policy.Evaluator
	wait time.Duration
}

// NewFactoryManagers returns what makes managers. publish registers the scopes of this service and returns once they stand.
func NewFactoryManagers(publish func(context.Context) error, grants *policyclient.Client, eval policy.Evaluator) *FactoryManagers {
	return &FactoryManagers{publish: publish, grants: grants, eval: eval, wait: managerWait}
}

// MakeManager grants the user every right in the factory, and waits until the caller's own checks know it.
func (m *FactoryManagers) MakeManager(ctx context.Context, tenantID, factoryID, userID string) error {
	if err := m.publish(ctx); err != nil {
		return fmt.Errorf("publish the scopes of the factory: %w", err)
	}
	if _, err := m.grants.CreateGrant(ctx, tenantID, string(token.PrincipalTypeHuman), userID, policy.FactoryManager().Scopes(factoryID), nil, false); err != nil {
		return fmt.Errorf("grant the manager of the factory: %w", err)
	}
	claims := claimsFromContext(ctx)
	// A token of an application holds no more than it did, however long this waits.
	if claims == nil || claims.Keelgate.PrincipalType != token.PrincipalTypeHuman {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, m.wait)
	defer cancel()
	for {
		held, err := m.eval.Scopes(ctx, policy.ScopesInput{Claims: claims, Current: true})
		if err == nil && policy.AnyScopeCovers(held, policy.FactoryScope(factoryID, policy.FactoryManage)) {
			return nil
		}
		select {
		case <-ctx.Done():
			// The grant stands. The page finds the factory a moment later.
			return nil
		case <-time.After(200 * time.Millisecond):
		}
	}
}
