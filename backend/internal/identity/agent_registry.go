package identity

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// AgentRegistry reports whether a slug names a live agent in a tenant.
type AgentRegistry interface {
	AgentLive(ctx context.Context, tenantID, slug string) (bool, error)
}

type postgresAgentRegistry struct {
	pool *storage.Pool
}

// NewPostgresAgentRegistry reads agent_types, the table keelgate-agents owns.
// A row exists before the agent's first instance and keeps deleted_at once the agent is deleted.
func NewPostgresAgentRegistry(pool *storage.Pool) AgentRegistry {
	return &postgresAgentRegistry{pool: pool}
}

func (r *postgresAgentRegistry) AgentLive(ctx context.Context, tenantID, slug string) (bool, error) {
	var live bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM agent_types
			WHERE tenant_id = $1 AND slug = $2 AND deleted_at IS NULL
		)`, tenantID, slug).Scan(&live)
	if err != nil {
		return false, fmt.Errorf("look up agent: %w", err)
	}
	return live, nil
}

// AgentTypeSlugs resolves the slug of an agent type from its id, the key the
// instance registry records. A deleted agent type still resolves: whether the
// agent is live is the exchange's decision, not the lookup's.
type AgentTypeSlugs interface {
	AgentTypeSlug(ctx context.Context, tenantID, agentTypeID string) (string, error)
}

// AgentTypeSlug reads the slug of the tenant's agent type, or ErrAgentNotFound
// when the tenant has no such agent type.
func (r *postgresAgentRegistry) AgentTypeSlug(ctx context.Context, tenantID, agentTypeID string) (string, error) {
	var slug string
	err := r.pool.QueryRow(ctx, `
		SELECT slug FROM agent_types
		WHERE tenant_id = $1 AND id = $2`, tenantID, agentTypeID).Scan(&slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrAgentNotFound
	}
	if err != nil {
		return "", fmt.Errorf("look up agent type: %w", err)
	}
	return slug, nil
}

// NewPostgresAgentTypeSlugs reads agent_types, the table keelgate-agents owns.
func NewPostgresAgentTypeSlugs(pool *storage.Pool) AgentTypeSlugs {
	return &postgresAgentRegistry{pool: pool}
}
