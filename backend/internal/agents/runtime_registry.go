package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// RuntimeSignal publishes one registry change. The Redis client implements it in cmd/keelgate-agents.
type RuntimeSignal func(ctx context.Context, channel string, payload []byte) error

// runtimeInstanceColumns is the column list every query of the registry reads, in the order scanRuntimeInstance scans.
const runtimeInstanceColumns = `id, tenant_id, kind, COALESCE(agent_type_id, ''), COALESCE(run_id, ''), addr, state, generation, config_hash, drain_until, created_at, updated_at`

// RuntimeRegistry is the instance registry in Postgres. It implements dockerruntime.Registry.
type RuntimeRegistry struct {
	pool   *storage.Pool
	signal RuntimeSignal
	logger logging.Logger
}

// NewRuntimeRegistry builds the registry on the pool. A nil signal publishes nothing.
func NewRuntimeRegistry(pool *storage.Pool, signal RuntimeSignal, logger logging.Logger) *RuntimeRegistry {
	return &RuntimeRegistry{pool: pool, signal: signal, logger: logger}
}

var _ dockerruntime.Registry = (*RuntimeRegistry)(nil)

// runtimeChange is the payload of a published change.
type runtimeChange struct {
	Op         string `json:"op"`
	ID         string `json:"id"`
	TenantID   string `json:"tenant_id"`
	Addr       string `json:"addr"`
	Generation int64  `json:"generation"`
}

// publish sends a change after its row is written. A failed publish is logged and not returned: the write already
// happened and the proxy's cache expires on its own.
func (r *RuntimeRegistry) publish(ctx context.Context, op, id, tenantID string, addr netip.Addr, generation int64) {
	if r.signal == nil {
		return
	}
	payload, err := json.Marshal(runtimeChange{Op: op, ID: id, TenantID: tenantID, Addr: addr.String(), Generation: generation})
	if err == nil {
		err = r.signal(ctx, agentsclient.RuntimeInstancesChannel, payload)
	}
	if err != nil && r.logger != nil {
		r.logger.Warn(ctx, "publish runtime instance change failed",
			logging.Field{Key: "op", Value: op}, logging.Field{Key: "instance", Value: id}, logging.Field{Key: "error", Value: err.Error()})
	}
}

func scanRuntimeInstance(row pgx.Row) (dockerruntime.Record, error) {
	var (
		rec         dockerruntime.Record
		kind, state string
		addr        netip.Addr
		drainUntil  *time.Time
		created     time.Time
		updated     time.Time
	)
	if err := row.Scan(&rec.ID, &rec.TenantID, &kind, &rec.AgentTypeID, &rec.RunID, &addr, &state, &rec.Generation, &rec.ConfigHash, &drainUntil, &created, &updated); err != nil {
		return dockerruntime.Record{}, err
	}
	rec.Kind, rec.State, rec.Addr, rec.CreatedAt, rec.UpdatedAt = dockerruntime.Kind(kind), dockerruntime.State(state), addr, created, updated
	if drainUntil != nil {
		rec.DrainUntil = *drainUntil
	}
	return rec, nil
}

// Insert records a new instance. It returns ErrAddrTaken when a live instance of the tenant holds the address.
func (r *RuntimeRegistry) Insert(ctx context.Context, rec dockerruntime.Record) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO runtime_instances (id, tenant_id, kind, agent_type_id, run_id, addr, state, generation, config_hash)
		VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), $6, $7, $8, $9)`,
		rec.ID, rec.TenantID, string(rec.Kind), rec.AgentTypeID, rec.RunID, rec.Addr, string(rec.State), max(rec.Generation, 1), rec.ConfigHash)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "runtime_instances_addr_idx" {
		return dockerruntime.ErrAddrTaken
	}
	if err != nil {
		return fmt.Errorf("insert runtime instance: %w", err)
	}
	return nil
}

// SetState sets an instance's state. A row that becomes lost is published, since the proxy must stop attributing
// its address.
func (r *RuntimeRegistry) SetState(ctx context.Context, id string, state dockerruntime.State) error {
	var (
		tenantID   string
		addr       netip.Addr
		generation int64
	)
	err := r.pool.QueryRow(ctx, `
		UPDATE runtime_instances SET state = $2, updated_at = now() WHERE id = $1
		RETURNING tenant_id, addr, generation`, id, string(state)).Scan(&tenantID, &addr, &generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return dockerruntime.ErrNoRecord
	}
	if err != nil {
		return fmt.Errorf("set runtime instance state: %w", err)
	}
	if state == dockerruntime.StateLost {
		r.publish(ctx, "lost", id, tenantID, addr, generation)
	}
	return nil
}

// Drain makes an instance draining, with the time its grace ends.
func (r *RuntimeRegistry) Drain(ctx context.Context, id string, until time.Time) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE runtime_instances SET state = 'draining', drain_until = $2, updated_at = now() WHERE id = $1`, id, until)
	if err != nil {
		return fmt.Errorf("drain runtime instance: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return dockerruntime.ErrNoRecord
	}
	return nil
}

// BindPool takes the oldest ready pool instance of the tenant under a row lock that skips rows another replica holds,
// so two replicas never take one instance, makes it an agent instance and publishes the bind after the row is written.
func (r *RuntimeRegistry) BindPool(ctx context.Context, tenantID, agentTypeID, configHash string) (dockerruntime.Record, error) {
	rec, err := scanRuntimeInstance(r.pool.QueryRow(ctx, `
		WITH picked AS (
			SELECT id FROM runtime_instances
			WHERE tenant_id = $1 AND kind = 'pool' AND state = 'ready'
			ORDER BY created_at, id
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		), bound AS (
			UPDATE runtime_instances r
			SET kind = 'agent', state = 'bound', agent_type_id = $2, config_hash = $3,
			    generation = r.generation + 1, updated_at = now()
			FROM picked WHERE r.id = picked.id
			RETURNING r.*
		)
		SELECT `+runtimeInstanceColumns+` FROM bound`, tenantID, agentTypeID, configHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return dockerruntime.Record{}, dockerruntime.ErrNoPoolInstance
	}
	if err != nil {
		return dockerruntime.Record{}, fmt.Errorf("bind pool instance: %w", err)
	}
	r.publish(ctx, "bound", rec.ID, rec.TenantID, rec.Addr, rec.Generation)
	return rec, nil
}

// Get returns one instance, or ErrNoRecord.
func (r *RuntimeRegistry) Get(ctx context.Context, id string) (dockerruntime.Record, error) {
	rec, err := scanRuntimeInstance(r.pool.QueryRow(ctx, `SELECT `+runtimeInstanceColumns+` FROM runtime_instances WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return dockerruntime.Record{}, dockerruntime.ErrNoRecord
	}
	if err != nil {
		return dockerruntime.Record{}, fmt.Errorf("get runtime instance: %w", err)
	}
	return rec, nil
}

// List returns the tenant's instances that are not lost, oldest first.
func (r *RuntimeRegistry) List(ctx context.Context, tenantID string) ([]dockerruntime.Record, error) {
	return r.list(ctx, `WHERE tenant_id = $1 AND state <> 'lost'`, tenantID)
}

// ListAll returns every instance that is not lost, oldest first.
func (r *RuntimeRegistry) ListAll(ctx context.Context) ([]dockerruntime.Record, error) {
	return r.list(ctx, `WHERE state <> 'lost'`)
}

func (r *RuntimeRegistry) list(ctx context.Context, where string, args ...any) ([]dockerruntime.Record, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+runtimeInstanceColumns+` FROM runtime_instances `+where+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("query runtime instances: %w", err)
	}
	defer rows.Close()
	var out []dockerruntime.Record
	for rows.Next() {
		rec, scanErr := scanRuntimeInstance(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("scan runtime instance: %w", scanErr)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// Delete removes an instance's row and publishes the removal after the row is gone. A missing row is not an error.
func (r *RuntimeRegistry) Delete(ctx context.Context, id string) error {
	var (
		tenantID   string
		addr       netip.Addr
		generation int64
	)
	err := r.pool.QueryRow(ctx, `DELETE FROM runtime_instances WHERE id = $1 RETURNING tenant_id, addr, generation`, id).Scan(&tenantID, &addr, &generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete runtime instance: %w", err)
	}
	r.publish(ctx, "removed", id, tenantID, addr, generation)
	return nil
}

// LookupInstance returns the live instance of the tenant at addr, or dockerruntime.ErrNoRecord. The enforcement proxy
// attributes a source address with it.
func (r *RuntimeRegistry) LookupInstance(ctx context.Context, tenantID string, addr netip.Addr) (dockerruntime.Record, error) {
	rec, err := scanRuntimeInstance(r.pool.QueryRow(ctx,
		`SELECT `+runtimeInstanceColumns+` FROM runtime_instances WHERE tenant_id = $1 AND addr = $2 AND state <> 'lost'`, tenantID, addr))
	if errors.Is(err, pgx.ErrNoRows) {
		return dockerruntime.Record{}, dockerruntime.ErrNoRecord
	}
	if err != nil {
		return dockerruntime.Record{}, fmt.Errorf("look up runtime instance: %w", err)
	}
	return rec, nil
}

// UseToolVolume forgets since when the tool volume is unused. The delete waits for the row lock of RemoveToolVolume.
func (r *RuntimeRegistry) UseToolVolume(ctx context.Context, volume string) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM unused_tool_volumes WHERE volume = $1`, volume); err != nil {
		return fmt.Errorf("record the use of a tool volume: %w", err)
	}
	return nil
}

// UnusedToolVolumes records the volumes as unused, from now for those that were not yet, and forgets every other. It
// returns those unused since before or longer.
func (r *RuntimeRegistry) UnusedToolVolumes(ctx context.Context, volumes []string, now, before time.Time) ([]string, error) {
	// A nil list would be NULL, which no row compares with.
	volumes = append([]string{}, volumes...)
	if _, err := r.pool.Exec(ctx, `DELETE FROM unused_tool_volumes WHERE volume <> ALL($1::text[])`, volumes); err != nil {
		return nil, fmt.Errorf("forget the tool volumes in use: %w", err)
	}
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO unused_tool_volumes (volume, unused_since) SELECT unnest($1::text[]), $2
		ON CONFLICT (volume) DO NOTHING`, volumes, now); err != nil {
		return nil, fmt.Errorf("record the unused tool volumes: %w", err)
	}
	rows, err := r.pool.Query(ctx, `SELECT volume FROM unused_tool_volumes WHERE volume = ANY($1) AND unused_since <= $2 ORDER BY volume`, volumes, before)
	if err != nil {
		return nil, fmt.Errorf("query the unused tool volumes: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read the unused tool volumes: %w", err)
	}
	return out, nil
}

// RemoveToolVolume calls remove while it holds the row of a volume that is still unused since before or longer, and
// deletes the row when that succeeds.
func (r *RuntimeRegistry) RemoveToolVolume(ctx context.Context, volume string, before time.Time, remove func(context.Context) error) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		var held bool
		err := r.pool.QueryRow(ctx, `SELECT true FROM unused_tool_volumes WHERE volume = $1 AND unused_since <= $2 FOR UPDATE`, volume, before).Scan(&held)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("lock an unused tool volume: %w", err)
		}
		if err = remove(ctx); err != nil {
			return err
		}
		if _, err = r.pool.Exec(ctx, `DELETE FROM unused_tool_volumes WHERE volume = $1`, volume); err != nil {
			return fmt.Errorf("forget a removed tool volume: %w", err)
		}
		return nil
	})
}
