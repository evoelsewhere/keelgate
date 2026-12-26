package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The configurations runs started with. runs.agent_config holds the digest, and agent_configs what is behind it.

// maxConfigVersions bounds the versions one read of an agent returns.
const maxConfigVersions = 20

// storedConfig is one kept configuration. Config is nil when the runs are from before configurations were kept.
type storedConfig struct {
	Digest string
	Config *agentConfig
}

// configVersion is a configuration with the runs of one agent that started with it.
type configVersion struct {
	storedConfig
	FirstRunAt time.Time
	LastRunAt  time.Time
	Runs       int
	// Own is false when a starter chose the model of every run of it: the agent itself never worked by it.
	Own bool
}

// configStore keeps configurations. *PostgresRepository implements it.
type configStore interface {
	// KeepAgentConfig stores a configuration once.
	KeepAgentConfig(ctx context.Context, tenantID, digest string, config []byte) error
	AgentConfig(ctx context.Context, tenantID, digest string) (storedConfig, error)
	// AgentConfigVersions are the configurations the agent's runs started with, the one used last first.
	AgentConfigVersions(ctx context.Context, tenantID, agentTypeID string, limit int) ([]configVersion, error)
	// ConfigBefore is the configuration of the agent's latest run before at that did not start with digest, and when
	// that run was created. found is false when there is none.
	ConfigBefore(ctx context.Context, tenantID, agentTypeID, digest string, at time.Time) (c storedConfig, ranAt time.Time, found bool, err error)
}

// SetConfigStore keeps the configuration of each run that starts. Without it only the digest is kept.
func (s *RunService) SetConfigStore(store configStore) { s.configs = store }

// keepAgentConfig stores what a digest stands for. A run starts without it: its digest still tells it from others.
func (s *RunService) keepAgentConfig(ctx context.Context, run Run, digest string, config []byte) {
	if s.configs == nil {
		return
	}
	if err := s.configs.KeepAgentConfig(ctx, run.TenantID, digest, config); err != nil {
		s.logger.Warn(ctx, "the run's configuration was not kept",
			logging.Field{Key: "run_id", Value: run.ID}, logging.Field{Key: "error", Value: err.Error()})
	}
}

func (r *PostgresRepository) KeepAgentConfig(ctx context.Context, tenantID, digest string, config []byte) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO agent_configs (tenant_id, digest, config) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, digest) DO NOTHING`, tenantID, digest, config)
	if err != nil {
		return fmt.Errorf("keep agent config: %w", err)
	}
	return nil
}

func (r *PostgresRepository) AgentConfig(ctx context.Context, tenantID, digest string) (storedConfig, error) {
	var raw []byte
	err := r.pool.QueryRow(ctx, `SELECT config FROM agent_configs WHERE tenant_id = $1 AND digest = $2`, tenantID, digest).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return storedConfig{Digest: digest}, nil
	}
	if err != nil {
		return storedConfig{}, fmt.Errorf("read agent config: %w", err)
	}
	return decodeConfig(digest, raw)
}

func (r *PostgresRepository) AgentConfigVersions(ctx context.Context, tenantID, agentTypeID string, limit int) ([]configVersion, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT v.agent_config, v.first_at, v.last_at, v.n, v.own, c.config
		FROM  (SELECT agent_config, MIN(created_at) AS first_at, MAX(created_at) AS last_at, COUNT(*) AS n, BOOL_OR(model_choice IS NULL) AS own
		       FROM   runs WHERE tenant_id = $1 AND agent_type_id = $2 AND agent_config IS NOT NULL
		       GROUP  BY agent_config ORDER BY MAX(created_at) DESC, agent_config LIMIT $3) v
		LEFT   JOIN agent_configs c ON c.tenant_id = $1 AND c.digest = v.agent_config
		ORDER  BY v.last_at DESC, v.agent_config`, tenantID, agentTypeID, limit)
	if err != nil {
		return nil, fmt.Errorf("query agent config versions: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (configVersion, error) {
		var v configVersion
		var raw []byte
		if err := row.Scan(&v.Digest, &v.FirstRunAt, &v.LastRunAt, &v.Runs, &v.Own, &raw); err != nil {
			return v, err
		}
		var err error
		v.storedConfig, err = decodeConfig(v.Digest, raw)
		return v, err
	})
}

func (r *PostgresRepository) ConfigBefore(ctx context.Context, tenantID, agentTypeID, digest string, at time.Time) (storedConfig, time.Time, bool, error) {
	var raw []byte
	var before string
	var ranAt time.Time
	err := r.pool.QueryRow(ctx, `
		SELECT r.agent_config, r.created_at, c.config
		FROM   runs r LEFT JOIN agent_configs c ON c.tenant_id = r.tenant_id AND c.digest = r.agent_config
		WHERE  r.tenant_id = $1 AND r.agent_type_id = $2 AND r.agent_config <> $3 AND r.created_at < $4
		ORDER  BY r.created_at DESC, r.id LIMIT 1`, tenantID, agentTypeID, digest, at).Scan(&before, &ranAt, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return storedConfig{}, time.Time{}, false, nil
	}
	if err != nil {
		return storedConfig{}, time.Time{}, false, fmt.Errorf("read the agent config before: %w", err)
	}
	c, err := decodeConfig(before, raw)
	return c, ranAt, true, err
}

func decodeConfig(digest string, raw []byte) (storedConfig, error) {
	c := storedConfig{Digest: digest}
	if len(raw) == 0 {
		return c, nil
	}
	c.Config = &agentConfig{}
	if err := json.Unmarshal(raw, c.Config); err != nil {
		return storedConfig{}, fmt.Errorf("decode agent config %s: %w", digest, err)
	}
	return c, nil
}
