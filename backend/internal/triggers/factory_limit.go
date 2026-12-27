package triggers

import (
	"context"
	"errors"
	"fmt"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// checkLimits refuses a trigger that uses what a factory it is in does not allow: the integration its source belongs to or its
// message goes through, and the model that chooses among its agents. What the agents themselves use is checked where they are
// saved and where a run starts. A limit that is nil allows everything.
func (s *TriggerService) checkLimits(ctx context.Context, t *Trigger, limits ...*policy.FactoryLimit) error {
	var bounded []*policy.FactoryLimit
	for _, l := range limits {
		if l.Limits() {
			bounded = append(bounded, l)
		}
	}
	if len(bounded) == 0 {
		return nil
	}
	integration := ""
	switch {
	case t.Message != nil:
		integration = t.Message.Integration
	case t.Kind == KindWebhook:
		src, err := s.repo.GetSource(ctx, t.TenantID, t.SourceID)
		if err != nil {
			return err
		}
		integration = src.Integration
	}
	model := ""
	if t.Routing != nil {
		model = t.Routing.Model
	}
	for _, l := range bounded {
		if over := l.OverTrigger(integration, s.connectionOf(t.TenantID, integration), model); len(over) > 0 {
			return fmt.Errorf("%w: %w", ErrValidation, policy.FactoryLimitError(over))
		}
	}
	return nil
}

// connectionOf is the connection of the integration, "" when it has none or is not known.
func (s *TriggerService) connectionOf(tenantID, integration string) string {
	if integration == "" || s.messages.integrations == nil {
		return ""
	}
	entry, _ := s.messages.integrations.get(tenantID, integration)
	return entry.Connection
}

// messageLimit is the limit of the factory that a message is in, nil for none. The caller may not see the factory.
func (s *TriggerService) messageLimit(ctx context.Context, tenantID, factoryID string) (*policy.FactoryLimit, error) {
	if factoryID == "" {
		return nil, nil
	}
	if s.selfToken == nil {
		return nil, errors.New("read the limit of the factory: no service token configured")
	}
	bearer, err := s.selfToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("get the token to read the limit of the factory: %w", err)
	}
	limit, err := s.agents.FactoryLimit(ctx, bearer, tenantID, factoryID)
	if err != nil {
		return nil, fmt.Errorf("read the limit of the factory: %w", err)
	}
	return limit, nil
}

// checkMessageLimit is checkLimits for an edit that sends a message elsewhere or moves it to another factory.
func (s *TriggerService) checkMessageLimit(ctx context.Context, t *Trigger, req UpdateTriggerRequest) error {
	if t.TargetKind != TargetKindMessage || (req.Message == nil && req.FactoryID == nil) {
		return nil
	}
	limit, err := s.messageLimit(ctx, t.TenantID, t.FactoryID)
	if err != nil {
		return err
	}
	return s.checkLimits(ctx, t, limit)
}
