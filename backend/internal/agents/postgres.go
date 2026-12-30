package agents

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// ErrNotFound is returned when a requested resource does not exist.
var ErrNotFound = errors.New("not found")

// likeEscaper escapes the LIKE wildcards and the escape character in a search term.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// ErrConflict is returned when a state transition is invalid (CAS mismatch).
var ErrConflict = errors.New("conflict")

// ErrSlugTaken is returned when a slug is already in use within a tenant.
var ErrSlugTaken = errors.New("slug already taken")

// ErrInvalidConnectivity is returned when an agent type's connectivity posture
// is malformed (bad mode or whitelist host). Handlers map it to a 400.
var ErrInvalidConnectivity = errors.New("invalid connectivity")

// ErrInvalidConnector is returned when an agent type's connector attachment is
// malformed (empty connection name or action). Handlers map it to a 400.
var ErrInvalidConnector = errors.New("invalid connector")

// ErrInvalidIdentityMode is returned when an agent type's identity mode is not
// autonomous or delegated. Handlers map it to a 400.
var ErrInvalidIdentityMode = errors.New("invalid identity mode")

// ErrInvalidFramework is returned when an agent type's framework is not one of
// the supported harnesses (internal/platform/harnesses).
var ErrInvalidFramework = errors.New("invalid framework")

// ErrIdentityModeImmutable is returned when an update attempts to change an
// agent type's identity mode — it is fixed at creation.
// Handlers map it to a 400.
var ErrIdentityModeImmutable = errors.New("identity_mode is immutable: it is set at creation and cannot be changed")

// ErrRunNotAcceptingMessages is returned when a message is sent to a run that is not in a state that accepts messages.
var ErrRunNotAcceptingMessages = errors.New("run not accepting messages")

// ErrRunStarting is returned when a message is sent to a run the scheduler has not started yet.
var ErrRunStarting = errors.New("run is starting")

// PostgresRepository implements Repository. Its writes record their spine events in the same transaction.
type PostgresRepository struct {
	pool *storage.Pool
}

// NewPostgresRepository creates a repository backed by the given pool.
func NewPostgresRepository(pool *storage.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

// ── Agent Types ───────────────────────────────────────────────────────────────

func (r *PostgresRepository) CreateAgentType(ctx context.Context, at AgentType) error {
	if at.ID == "" {
		at.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	connectivityJSON, mErr := json.Marshal(at.Connectivity)
	if mErr != nil {
		return fmt.Errorf("marshal connectivity: %w", mErr)
	}
	connectorsJSON, mErr := json.Marshal(at.Connectors)
	if mErr != nil {
		return fmt.Errorf("marshal connectors: %w", mErr)
	}
	attached, before, err := r.agentAttachments(ctx, at)
	if err != nil {
		return err
	}
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		if err := r.lockAttachments(ctx, at.TenantID, attached, before); err != nil {
			return err
		}
		// An imported agent is in the factory of its import, whatever stands here.
		if at.ResourceUID == "" {
			if err := holdFactory(ctx, tx, at.TenantID, at.FactoryID); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO agent_types
				(id, tenant_id, name, slug, description, system_prompt, framework, grant_scopes, max_concurrent_runs, state, model_id, created_at, updated_at, connectivity, connectors, mcp_tools, identity_mode, guardrails, created_by, source, resource_uid, resource_generation, repository, idle_timeout_secs, reasoning_effort, run_model_choice, repository_content, creation_budget, trial_of, factory_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb,$15::jsonb,$16,$17,$18::jsonb,$19,$20,NULLIF($21, ''),$22,NULLIF($23, ''),$24,$25,$26,$27,$28,NULLIF($29, ''),NULLIF($30, ''))`,
			at.ID, at.TenantID, at.Name, at.Slug, at.Description, at.SystemPrompt, string(at.Framework),
			at.GrantScopes, at.MaxConcurrentRuns, string(at.State), at.ModelID, now, now, string(connectivityJSON), string(connectorsJSON), at.MCPTools, string(at.IdentityMode.OrDefault()),
			guardrailsColumn(at.Guardrails), at.CreatedBy, cmp.Or(at.Source, declarative.SourceAPI), at.ResourceUID, at.ResourceGeneration, at.Repository,
			storage.NullIfZero(at.IdleTimeoutSecs), string(at.ReasoningEffort), string(at.RunModelChoice.OrDefault()),
			at.RepositoryContent, at.Budget, at.TrialOf, at.FactoryID,
		)
		if err != nil {
			if isUniqueViolation(err) {
				return ErrSlugTaken
			}
			return fmt.Errorf("insert agent_type: %w", err)
		}
		if err = writeAgentEnvironments(ctx, tx, at.ID, at.Environments); err != nil {
			return err
		}
		if err = writeAgentBundles(ctx, tx, at.ID, at.Bundles); err != nil {
			return err
		}
		created, err := r.GetAgentType(ctx, at.ID)
		if err != nil {
			return err
		}
		return events.Publish(ctx, r.pool, agentEvent(events.AgentCreated, *created, nil))
	})
}

// writeAgentEnvironments replaces an agent's environment links.
func writeAgentEnvironments(ctx context.Context, tx pgx.Tx, agentTypeID string, envs []AgentEnvironment) error {
	if _, err := tx.Exec(ctx, `DELETE FROM agent_environments WHERE agent_type_id=$1`, agentTypeID); err != nil {
		return fmt.Errorf("clear agent environments: %w", err)
	}
	for _, e := range envs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO agent_environments (agent_type_id, environment_id, is_default) VALUES ($1,$2,$3)`,
			agentTypeID, e.EnvironmentID, e.IsDefault,
		); err != nil {
			return fmt.Errorf("attach environment %q: %w", e.EnvironmentID, err)
		}
	}
	return nil
}

// writeAgentBundles replaces an agent's skill bundle slugs.
func writeAgentBundles(ctx context.Context, tx pgx.Tx, agentTypeID string, slugs []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM agent_bundles WHERE agent_type_id=$1`, agentTypeID); err != nil {
		return fmt.Errorf("clear agent bundles: %w", err)
	}
	if len(slugs) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO agent_bundles (agent_type_id, bundle_slug) SELECT $1, unnest($2::text[]) ON CONFLICT DO NOTHING`,
		agentTypeID, slugs,
	); err != nil {
		return fmt.Errorf("assign agent bundles: %w", err)
	}
	return nil
}

// ListAgentTypesByBundle returns the live agents in a tenant assigned the skill bundle slug.
func (r *PostgresRepository) ListAgentTypesByBundle(ctx context.Context, tenantID, slug string) ([]AgentType, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+agentTypeColumns+`
		FROM agent_types
		WHERE tenant_id = $1 AND deleted_at IS NULL AND trial_of IS NULL
		  AND id IN (SELECT agent_type_id FROM agent_bundles WHERE bundle_slug = $2)
		ORDER BY created_at DESC`, tenantID, slug)
	if err != nil {
		return nil, fmt.Errorf("query agent_types by bundle: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (AgentType, error) {
		at, err := scanAgentType(row)
		if err != nil {
			return AgentType{}, err
		}
		return *at, nil
	})
}

func (r *PostgresRepository) GetAgentType(ctx context.Context, id string) (*AgentType, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT `+agentTypeColumns+`
		FROM agent_types WHERE id = $1 AND deleted_at IS NULL`, id)
	return scanAgentType(row)
}

// GetAgentTypeWithDeleted returns the agent type even when it is deleted. Run reads use it to show a deleted agent's runs.
func (r *PostgresRepository) GetAgentTypeWithDeleted(ctx context.Context, id string) (*AgentType, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT `+agentTypeColumns+`
		FROM agent_types WHERE id = $1`, id)
	return scanAgentType(row)
}

// lockAgentType reads a live agent type and locks its row until the transaction ends.
func (r *PostgresRepository) lockAgentType(ctx context.Context, id string) (*AgentType, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT `+agentTypeColumns+`
		FROM agent_types WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id)
	return scanAgentType(row)
}

func (r *PostgresRepository) GetAgentTypeBySlug(ctx context.Context, tenantID, slug string) (*AgentType, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT `+agentTypeColumns+`
		FROM agent_types WHERE tenant_id = $1 AND slug = $2 AND deleted_at IS NULL`, tenantID, slug)
	return scanAgentType(row)
}

// ListDeclaredAgentTypes returns the slug and resource UID of a tenant's live agent types projected from resources.
func (r *PostgresRepository) ListDeclaredAgentTypes(ctx context.Context, tenantID string) ([]declarative.Declared, error) {
	return r.listDeclared(ctx, `SELECT slug, resource_uid FROM agent_types WHERE tenant_id = $1 AND source = 'declared' AND deleted_at IS NULL ORDER BY slug`, tenantID)
}

func (r *PostgresRepository) ListAgentTypes(ctx context.Context, tenantID string) ([]AgentType, error) {
	return r.listAgentTypes(ctx, `
		SELECT `+agentTypeColumns+`
		FROM agent_types WHERE tenant_id = $1 AND deleted_at IS NULL AND trial_of IS NULL ORDER BY created_at DESC`, tenantID)
}

// ListAgentTypesWithDeleted lists a tenant's agent types, deleted ones included. Run reads scope by it, so the runs of
// trials are in no list of runs and no figure over them.
func (r *PostgresRepository) ListAgentTypesWithDeleted(ctx context.Context, tenantID string) ([]AgentType, error) {
	return r.listAgentTypes(ctx, `
		SELECT `+agentTypeColumns+`
		FROM agent_types WHERE tenant_id = $1 AND trial_of IS NULL ORDER BY created_at DESC`, tenantID)
}

func (r *PostgresRepository) listAgentTypes(ctx context.Context, query string, args ...any) ([]AgentType, error) {
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query agent_types: %w", err)
	}
	defer rows.Close()

	var out []AgentType
	for rows.Next() {
		at, err := scanAgentType(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *at)
	}
	return out, rows.Err()
}

func (r *PostgresRepository) UpdateAgentType(ctx context.Context, at AgentType) error {
	connectivityJSON, mErr := json.Marshal(at.Connectivity)
	if mErr != nil {
		return fmt.Errorf("marshal connectivity: %w", mErr)
	}
	connectorsJSON, mErr := json.Marshal(at.Connectors)
	if mErr != nil {
		return fmt.Errorf("marshal connectors: %w", mErr)
	}
	// identity_mode is deliberately absent from the SET list: it is immutable
	// after creation (the service layer rejects changes; the storage layer never
	// writes it on update).
	attached, attachedBefore, err := r.agentAttachments(ctx, at)
	if err != nil {
		return err
	}
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		// Before the row's lock: a delete takes the two in this order.
		if err := r.lockAttachments(ctx, at.TenantID, attached, attachedBefore); err != nil {
			return err
		}
		before, err := r.lockAgentType(ctx, at.ID)
		if err != nil {
			return err
		}
		if before.ResourceUID == "" && at.FactoryID != before.FactoryID {
			if err = holdFactory(ctx, tx, at.TenantID, at.FactoryID); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `
			UPDATE agent_types
			SET name=$1, slug=$2, description=$3, system_prompt=$4, framework=$5, grant_scopes=$6, max_concurrent_runs=$7, model_id=$8, updated_at=$9, connectivity=$10::jsonb, connectors=$11::jsonb, mcp_tools=$12, guardrails=$13::jsonb, resource_generation=$15, repository=NULLIF($16, ''), idle_timeout_secs=$17, reasoning_effort=$18, run_model_choice=$19, repository_content=$20,
				factory_id = CASE WHEN resource_uid IS NULL THEN NULLIF($21, '') ELSE factory_id END
			WHERE id=$14 AND deleted_at IS NULL`,
			at.Name, at.Slug, at.Description, at.SystemPrompt, string(at.Framework), at.GrantScopes, at.MaxConcurrentRuns, at.ModelID, time.Now().UTC(), string(connectivityJSON), string(connectorsJSON), at.MCPTools,
			guardrailsColumn(at.Guardrails), at.ID, at.ResourceGeneration, at.Repository, storage.NullIfZero(at.IdleTimeoutSecs),
			string(at.ReasoningEffort), string(at.RunModelChoice.OrDefault()), at.RepositoryContent, at.FactoryID,
		)
		if err != nil {
			return fmt.Errorf("update agent_type: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err = writeAgentEnvironments(ctx, tx, at.ID, at.Environments); err != nil {
			return err
		}
		if err = writeAgentBundles(ctx, tx, at.ID, at.Bundles); err != nil {
			return err
		}
		after, err := r.GetAgentType(ctx, at.ID)
		if err != nil {
			return err
		}
		changed := events.Changed(newAgentFields(*before), newAgentFields(*after))
		if len(changed) == 0 {
			return nil
		}
		return events.Publish(ctx, r.pool, agentEvent(events.AgentUpdated, withReason(*after, at.untriedReason), changed))
	})
}

func (r *PostgresRepository) SetAgentTypeState(ctx context.Context, id string, from, to AgentTypeState) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE agent_types SET state=$1, updated_at=$2,
			activated_at = CASE WHEN $1 = 'active' THEN $2 ELSE activated_at END,
			creation_budget = CASE WHEN $1 = 'active' THEN NULL ELSE creation_budget END
		WHERE id=$3 AND state=$4`,
		string(to), time.Now().UTC(), id, string(from),
	)
	if err != nil {
		return fmt.Errorf("set agent_type state: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

// ListActiveAgentTypes returns the active agent types of every tenant.
func (r *PostgresRepository) ListActiveAgentTypes(ctx context.Context) ([]AgentType, error) {
	return r.listAgentTypesInState(ctx, AgentTypeStateActive)
}

// ListProvisioningAgentTypes returns the agent types of every tenant whose creation has not finished.
func (r *PostgresRepository) ListProvisioningAgentTypes(ctx context.Context) ([]AgentType, error) {
	return r.listAgentTypesInState(ctx, AgentTypeStateProvisioning)
}

// ListDeletingAgentTypes returns the agent types of every tenant whose deletion has not finished.
func (r *PostgresRepository) ListDeletingAgentTypes(ctx context.Context) ([]AgentType, error) {
	return r.listAgentTypesInState(ctx, AgentTypeStateDeleting)
}

func (r *PostgresRepository) listAgentTypesInState(ctx context.Context, state AgentTypeState) ([]AgentType, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+agentTypeColumns+`
		FROM agent_types WHERE state = $1 ORDER BY created_at`, string(state))
	if err != nil {
		return nil, fmt.Errorf("query %s agent_types: %w", state, err)
	}
	defer rows.Close()

	var out []AgentType
	for rows.Next() {
		at, err := scanAgentType(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *at)
	}
	return out, rows.Err()
}

func (r *PostgresRepository) ListAllAgentTypeSlugs(ctx context.Context) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT DISTINCT slug FROM agent_types WHERE deleted_at IS NULL AND trial_of IS NULL ORDER BY slug`)
	if err != nil {
		return nil, fmt.Errorf("query agent_type slugs: %w", err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, err
		}
		out = append(out, slug)
	}
	return out, rows.Err()
}

// DeleteAgentType removes the row. Only a failed first provisioning uses it; agent deletion is SoftDeleteAgentType.
func (r *PostgresRepository) DeleteAgentType(ctx context.Context, id string) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		at, err := r.GetAgentTypeWithDeleted(ctx, id)
		if err != nil {
			return err
		}
		if _, err := r.pool.Exec(ctx, `DELETE FROM agent_types WHERE id=$1`, id); err != nil {
			return fmt.Errorf("delete agent_type: %w", err)
		}
		return events.Publish(ctx, r.pool, agentEvent(events.AgentDeleted, *at, nil))
	})
}

// SoftDeleteAgentType detaches the agent's environments and marks it deleted. The row stays for its runs.
func (r *PostgresRepository) SoftDeleteAgentType(ctx context.Context, id string) error {
	// The row lock comes first. A concurrent UpdateAgentType waits and then matches no row,
	// so it cannot re-attach environments after they are removed.
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		before, err := r.lockAgentType(ctx, id)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		if _, err := tx.Exec(ctx, `
			UPDATE agent_types SET state=$1, deleted_at=$2, updated_at=$2
			WHERE id=$3`,
			string(AgentTypeStateDeleted), now, id,
		); err != nil {
			return fmt.Errorf("soft delete agent_type: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agent_environments WHERE agent_type_id=$1`, id); err != nil {
			return fmt.Errorf("delete agent environments: %w", err)
		}
		if err := r.deleteConsoleGradersOfAgent(ctx, before.TenantID, id); err != nil {
			return err
		}
		return events.Publish(ctx, r.pool, agentEvent(events.AgentDeleted, *before, nil))
	})
}

// ── Runs ──────────────────────────────────────────────────────────────────────

// CreateRun inserts a pending run. A run with a trigger and a delivery id is skipped when
// runs_trigger_delivery_key already holds that (tenant, trigger, delivery, agent type); the caller
// then reads the first run with GetRunByDelivery. Other runs take a plain insert.
// A run with sources is linked in a savepoint.
// A failed link is returned as linkErr, and the run is still created.
// A run that would go on with a loop of agents is not created, and txErr is then ErrRunLoop. Nor is one that a trigger
// starts for a ticket at its limit, and txErr is then a *TicketLimitError.
func (r *PostgresRepository) CreateRun(ctx context.Context, run Run) (inserted bool, linkErr, txErr error) {
	if run.ID == "" {
		run.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	// Trigger attribution is written at insert and never updated: it records why
	// the run exists, which cannot change after it starts.
	var triggerID, triggerName, triggerKind, deliveryID *string
	var triggerIdleTimeout *int
	var sender RunSender
	triggerIDs := append([]string{}, run.TriggerIDs...)
	sourcesJSON, encErr := json.Marshal(mergeRunSources(nil, run.Sources))
	if encErr != nil {
		return false, nil, fmt.Errorf("encode run sources: %w", encErr)
	}
	if run.StartedBy != nil {
		triggerID = storage.NullIfZero(run.StartedBy.TriggerID)
		triggerName = storage.NullIfZero(run.StartedBy.TriggerName)
		triggerKind = storage.NullIfZero(run.StartedBy.TriggerKind)
		deliveryID = storage.NullIfZero(run.StartedBy.DeliveryID)
		triggerIdleTimeout = storage.NullIfZero(run.StartedBy.IdleTimeoutSecs)
		sender = storage.Deref(run.StartedBy.Sender)
		if id := run.StartedBy.TriggerID; id != "" && !slices.Contains(triggerIDs, id) {
			triggerIDs = append(triggerIDs, id)
		}
	}
	conflict := conflictOf(run)
	txErr = storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		tag, err := r.pool.Exec(ctx, `
			INSERT INTO runs
				(id, tenant_id, agent_type_id, state, created_by, created_at, updated_at,
				 trigger_id, trigger_name, trigger_kind, delivery_id, initial_message, trace_parent, caused_by, chain_depth, trigger_ids, sources,
				 started_by_user_id, sender_external_id, sender_name, sender_match, sender_provider, sender_listed, trigger_idle_timeout_secs,
				 model_id, reasoning_effort, model_choice, initial_tagged, rerun_of, attempt)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30)`+conflict,
			run.ID, run.TenantID, run.AgentTypeID, string(RunStatePending), run.CreatedBy, now, now,
			triggerID, triggerName, triggerKind, deliveryID, run.InitialMessage, storage.NullIfZero(run.TraceParent),
			storage.NullIfZero(run.CausedBy), run.ChainDepth, triggerIDs, sourcesJSON,
			storage.NullIfZero(sender.UserID), storage.NullIfZero(sender.ExternalID), storage.NullIfZero(sender.Name), storage.NullIfZero(sender.Match),
			storage.NullIfZero(sender.Provider), sender.Listed, triggerIdleTimeout,
			storage.NullIfZero(run.ModelID), string(run.ReasoningEffort), storage.NullIfZero(string(run.modelChoice)), run.InitialTagged, storage.NullIfZero(run.RerunOf), max(run.attempt, 1))
		if err != nil {
			return fmt.Errorf("insert run: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return nil
		}
		inserted = true
		in := linkInput{own: run.Sources, linkRunID: run.LinkRunID, references: run.References}
		var lockErr error
		if in.any() {
			lockErr = r.lockInSavepoint(ctx, run.TenantID)
		}
		if linkErr, err = r.linkAndPublish(ctx, run.TenantID, run.ID, in, lockErr, createdEvent); err != nil {
			return err
		}
		if err := r.refuseLoop(ctx, run); err != nil {
			return err
		}
		return r.refuseOverTicketLimit(ctx, run, linkErr)
	})
	if txErr != nil {
		return false, nil, txErr
	}
	return inserted, linkErr, nil
}

// conflictOf is the ON CONFLICT clause of the insert of run, empty for a run that no other one can stand for.
func conflictOf(run Run) string {
	byDelivery := run.StartedBy != nil && run.StartedBy.TriggerID != "" && run.StartedBy.DeliveryID != ""
	switch {
	case byDelivery && run.RerunOf != "":
		// The delivery has a second run already, or a person runs the first one again.
		return ` ON CONFLICT DO NOTHING`
	case byDelivery:
		return ` ON CONFLICT ON CONSTRAINT runs_trigger_delivery_key DO NOTHING`
	case run.RerunOf != "":
		return ` ON CONFLICT (rerun_of) WHERE ` + openRunPredicate + ` DO NOTHING`
	}
	return ""
}

// linkInput is what a start or join links: the run's own sources, the run
// that emitted its event, and the references its delivery's text cites.
type linkInput struct {
	own        []RunSource
	linkRunID  string
	references []RunReference
}

// any reports whether a start or join has anything to link.
func (in linkInput) any() bool {
	return len(in.own) > 0 || in.linkRunID != "" || len(in.references) > 0
}

// linkAndPublish links the run when it has anything to link, then records the
// event the run's re-read row gives and the run's agents.run.linked event.
func (r *PostgresRepository) linkAndPublish(ctx context.Context, tenantID, runID string, in linkInput, lockErr error,
	event func(Run) events.Event) (linkErr, err error) {
	var link runLink
	if in.any() {
		if link, linkErr, err = r.linkOwnSources(ctx, tenantID, runID, in, lockErr); err != nil {
			return nil, err
		}
	}
	run, err := r.GetRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if event != nil {
		if err := events.Publish(ctx, r.pool, event(*run)); err != nil {
			return nil, err
		}
	}
	return linkErr, r.publishLinked(ctx, *run, link)
}

// LinkRunSources adds sources to the run and links it, with no start or join.
// A failed link is returned as linkErr
// with the sources still recorded.
func (r *PostgresRepository) LinkRunSources(ctx context.Context, tenantID, runID string, sources []RunSource) (linkErr, txErr error) {
	txErr = storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		var err error
		linkErr, err = r.linkAndPublish(ctx, tenantID, runID, linkInput{own: sources}, r.lockInSavepoint(ctx, tenantID), nil)
		return err
	})
	if txErr != nil {
		return nil, txErr
	}
	return linkErr, nil
}

// linkOwnSources records the run's own sources and the objects its references
// match, and links it in a savepoint with linkRunID's chain when it is set.
// lockErr is the result of taking the tenant lock: without it the run is not
// linked and gains no inferred source, and lockErr is the link's error. err
// fails the caller's transaction.
func (r *PostgresRepository) linkOwnSources(ctx context.Context, tenantID, runID string, in linkInput, lockErr error) (link runLink, linkErr, err error) {
	own := in.own
	if lockErr == nil && len(in.references) > 0 {
		var inferred []RunSource
		if linkErr = storage.WithSavepoint(ctx, func(ctx context.Context) error {
			inferred, err = r.inferredSources(ctx, tenantID, runID, in.references)
			return err
		}); linkErr == nil {
			own = slices.Concat(own, inferred)
		}
	}
	chain, added, err := r.recordOwnSources(ctx, tenantID, runID, own)
	if err != nil {
		return runLink{}, nil, err
	}
	if lockErr != nil {
		return runLink{}, lockErr, nil
	}
	link, err = r.linkInSavepoint(ctx, tenantID, runID, own, chain, in.linkRunID)
	link.objects = added
	return link, errors.Join(linkErr, err), nil
}

// publishLinked records agents.run.linked for a link that changed the run's chain or objects.
func (r *PostgresRepository) publishLinked(ctx context.Context, run Run, link runLink) error {
	if !link.publishes() {
		return nil
	}
	return events.Publish(ctx, r.pool, linkedEvent(run, link))
}

// GetRunByDelivery returns the run of the agent type a trigger delivery started, or ErrNotFound.
func (r *PostgresRepository) GetRunByDelivery(ctx context.Context, tenantID, triggerID, deliveryID, agentTypeID string, attempt int) (*Run, error) {
	row := r.pool.QueryRow(ctx, selectRun+` WHERE r.tenant_id=$1 AND r.trigger_id=$2 AND r.delivery_id=$3 AND r.agent_type_id=$4 AND r.attempt=$5`,
		tenantID, triggerID, deliveryID, agentTypeID, attempt)
	return scanRun(row)
}

// selectRun joins agent_types so every run read carries the agent's identity mode, slug and name.
// Agent deletion keeps the agent_types row, so the inner join never drops a run.
// The matched sender's display name comes from identity's user_profiles at query time, as the migrations ADR permits.
const selectRun = `SELECT ` + runColumns + ` FROM runs r JOIN agent_types at ON at.id = r.agent_type_id`

const runColumns = `
	r.id, r.tenant_id, r.agent_type_id, r.state, COALESCE(r.instance_id, ''), r.created_by, r.started_at, r.completed_at, r.created_at, r.updated_at, r.summary, r.delegation_jti, r.agent_config, at.identity_mode, at.slug, at.name,
	r.trigger_id, r.trigger_name, r.trigger_kind, r.delivery_id, r.environment_id, r.trace_parent, r.deleted_at, r.caused_by, r.chain_depth, r.trigger_ids, r.sources,
	r.started_by_user_id, r.sender_external_id, r.sender_name, r.sender_match, r.sender_provider, r.sender_listed, r.trigger_idle_timeout_secs,
	(SELECT sp.display_name FROM user_profiles sp WHERE sp.id = r.started_by_user_id AND sp.tenant_id = r.tenant_id), r.link_chain_id::text, r.skills, r.reasoning_effort, COALESCE(r.model_id, ''), COALESCE(r.model_choice, ''), COALESCE(r.rerun_of, ''), r.record_deleted_at, COALESCE(r.record_kept_days, 0)`

// GetRun returns the run, a terminated one included.
func (r *PostgresRepository) GetRun(ctx context.Context, id string) (*Run, error) {
	row := r.pool.QueryRow(ctx, selectRun+` WHERE r.id=$1`, id)
	return scanRun(row)
}

// ListRuns returns up to q.Limit runs in scope, newest first, after q.After.
// The scope is part of the query, so a page holds only runs the caller may read.
func (r *PostgresRepository) ListRuns(ctx context.Context, tenantID string, q RunListQuery) ([]Run, error) {
	query, args := appendScope(selectRunRow+` WHERE r.tenant_id=$1 AND r.deleted_at IS NULL`, []any{tenantID}, q.Scope)
	if len(q.States) > 0 {
		args = append(args, stateStrings(q.States))
		query += fmt.Sprintf(" AND r.state = ANY($%d)", len(args))
	}
	if q.StartedByTrigger {
		// Matches scanRun, which reads a run as trigger-started only when trigger_id is non-empty.
		query += " AND r.trigger_id <> ''"
	}
	if q.CreatedByMe {
		// An empty subject owns no run.
		args = append(args, q.Scope.Vis.Subject)
		query += fmt.Sprintf(" AND $%[1]d <> '' AND r.created_by = $%[1]d", len(args))
	}
	if q.Mine {
		// The caller created the run, or its sender was matched to the caller. An empty subject matches nothing.
		args = append(args, q.Scope.Vis.Subject)
		query += fmt.Sprintf(" AND $%[1]d <> '' AND (r.created_by = $%[1]d OR r.started_by_user_id = $%[1]d)", len(args))
	}
	if q.StartedByUser != "" {
		// Narrows the scoped rows above and widens nothing. An empty subject matched no sender.
		args = append(args, q.startedByUserID())
		query += fmt.Sprintf(" AND $%[1]d <> '' AND r.started_by_user_id = $%[1]d", len(args))
	}
	if len(q.TriggerKinds) > 0 {
		args = append(args, q.TriggerKinds)
		kinds := fmt.Sprintf("r.trigger_kind = ANY($%d)", len(args))
		if slices.Contains(q.TriggerKinds, triggerKindNone) {
			// No trigger started the run, read the way scanRun reads it.
			kinds += " OR COALESCE(r.trigger_id, '') = ''"
		}
		query += " AND (" + kinds + ")"
	}
	if q.Search != "" {
		// A filter on the tenant walk: no index serves a substring match.
		// The sender's person name is searched as ShownPersonName shows it.
		args = append(args, "%"+likeEscaper.Replace(q.Search)+"%")
		query += fmt.Sprintf(` AND (r.summary ILIKE $%[1]d OR at.name ILIKE $%[1]d OR r.trigger_name ILIKE $%[1]d OR up.display_name ILIKE $%[1]d
			OR r.sender_name ILIKE $%[1]d
			OR EXISTS (SELECT 1 FROM user_profiles sp WHERE sp.id = r.started_by_user_id AND sp.tenant_id = r.tenant_id AND sp.display_name ILIKE $%[1]d
				AND sp.display_name <> sp.id))`, len(args))
	}
	query, args = appendGradeFilter(query, args, q.Grade)
	query, args = appendRunBounds(query, args, q)
	if q.After != nil {
		args = append(args, q.After.CreatedAt, q.After.ID)
		query += fmt.Sprintf(" AND (r.created_at, r.id) < ($%d, $%d)", len(args)-1, len(args))
	}
	// id breaks created_at ties, which keeps both the page boundary and the cursor stable.
	args = append(args, q.Limit)
	query += fmt.Sprintf(" ORDER BY r.created_at DESC, r.id DESC LIMIT $%d", len(args))

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query runs: %w", err)
	}
	defer rows.Close()

	var out []Run
	for rows.Next() {
		run, err := scanRunRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *run)
	}
	return out, rows.Err()
}

// appendRunBounds adds when a run was created and ended, and why it failed, to a run query (runs as r).
func appendRunBounds(query string, args []any, q RunListQuery) (string, []any) {
	for _, b := range []struct {
		clause string
		at     time.Time
	}{
		{"r.created_at >=", q.CreatedAfter},
		{"r.created_at <", q.CreatedBefore},
		{"r.completed_at >=", q.EndedAfter},
		{"r.completed_at <", q.EndedBefore},
	} {
		if !b.at.IsZero() {
			args = append(args, b.at)
			query += fmt.Sprintf(" AND %s $%d", b.clause, len(args))
		}
	}
	if q.Error != "" {
		args = append(args, unsuccessfulStates, events.Enum("run_error"), q.Error)
		query += fmt.Sprintf(" AND r.state = ANY($%d) AND %s = $%d", len(args)-2, runErrorSQL("r", len(args)-1), len(args))
	}
	return query, args
}

// PersonName returns a person's display name in identity's user_profiles, "" when
// they have none of their own or no row. The migrations ADR permits the read at query time.
func (r *PostgresRepository) PersonName(ctx context.Context, tenantID, userID string) (string, error) {
	var name *string
	err := r.pool.QueryRow(ctx, `SELECT display_name FROM user_profiles WHERE id = $1 AND tenant_id = $2`, userID, tenantID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read person name: %w", err)
	}
	return identityclient.ShownPersonName(storage.Deref(name), userID), nil
}

// selectRunRow reads a run as a list row, with the starter's display name from identity's
// user_profiles, read at query time as the migrations ADR permits.
const selectRunRow = `SELECT ` + runColumns + `, COALESCE(up.display_name, '')
	FROM runs r JOIN agent_types at ON at.id = r.agent_type_id
	LEFT JOIN user_profiles up ON up.id = r.created_by AND up.tenant_id = r.tenant_id`

// scanRunRow scans a selectRunRow row.
func scanRunRow(s scanner) (*Run, error) {
	var name string
	run, err := scanRun(s, &name)
	if err != nil {
		return nil, err
	}
	run.CreatedByName = name
	return run, nil
}

// GetRunRows returns the tenant's runs among ids in the shape of list rows, terminated ones included.
func (r *PostgresRepository) GetRunRows(ctx context.Context, tenantID string, ids []string) ([]Run, error) {
	rows, err := r.pool.Query(ctx, selectRunRow+` WHERE r.tenant_id=$1 AND r.id = ANY($2)`, tenantID, ids)
	if err != nil {
		return nil, fmt.Errorf("query run rows: %w", err)
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		run, err := scanRunRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *run)
	}
	return out, rows.Err()
}

// RunUsageTotals sums inference_usage per run for the given runs in one query,
// using idx_inference_usage_run_id. The table belongs to the inference gateway;
// a cross-service read at query time is allowed by the database migrations ADR.
func (r *PostgresRepository) RunUsageTotals(ctx context.Context, tenantID string, runIDs []string) (map[string]RunUsage, error) {
	out := make(map[string]RunUsage, len(runIDs))
	if len(runIDs) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT run_id,
		       COALESCE(SUM(estimated_cost_usd), 0)::float8,
		       COALESCE(SUM(prompt_tokens), 0)::bigint,
		       COALESCE(SUM(completion_tokens), 0)::bigint,
		       COALESCE(SUM(cache_read_input_tokens), 0)::bigint,
		       COALESCE(SUM(cache_creation_input_tokens), 0)::bigint,
		       COUNT(*)
		FROM inference_usage
		WHERE tenant_id = $1 AND run_id = ANY($2)
		GROUP BY run_id`, tenantID, runIDs)
	if err != nil {
		return nil, fmt.Errorf("query run usage: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var u RunUsage
		if err := rows.Scan(&id, &u.CostUSD, &u.InputTokens, &u.OutputTokens, &u.CacheReadTokens, &u.CacheCreationTokens, &u.RequestCount); err != nil {
			return nil, fmt.Errorf("scan run usage: %w", err)
		}
		out[id] = u
	}
	return out, rows.Err()
}

func (r *PostgresRepository) SetRunState(ctx context.Context, id string, from, to RunState) error {
	now := time.Now().UTC()
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		var tag interface{ RowsAffected() int64 }
		var err error
		// Every terminal state stamps completed_at. The scaler's idle clock reads it.
		if to.Terminal() {
			tag, err = r.pool.Exec(ctx, `
				UPDATE runs SET state=$1, completed_at=$2, updated_at=$2
				WHERE id=$3 AND state=$4 AND deleted_at IS NULL AND state IN (`+occupancySQLList()+`)`,
				string(to), now, id, string(from),
			)
		} else {
			tag, err = r.pool.Exec(ctx, `
				UPDATE runs SET state=$1, updated_at=$2
				WHERE id=$3 AND state=$4 AND deleted_at IS NULL AND state IN (`+occupancySQLList()+`)`,
				string(to), now, id, string(from),
			)
		}
		if err != nil {
			return fmt.Errorf("set run state: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrConflict
		}
		if err := r.publishState(ctx, id, from, to); err != nil {
			return err
		}
		if !to.Terminal() {
			return nil
		}
		return r.enqueueGradeJobs(ctx, id)
	})
}

// publishState records the event of run id moving from from to to, if that change has one.
func (r *PostgresRepository) publishState(ctx context.Context, id string, from, to RunState) error {
	if _, ok := stateEventType(from, to); !ok {
		return nil
	}
	run, err := r.GetRun(ctx, id)
	if err != nil {
		return err
	}
	lastError, err := r.lastRunError(ctx, *run)
	if err != nil {
		return err
	}
	ev, _ := stateEvent(from, *run, lastError)
	return events.Publish(ctx, r.pool, ev)
}

// runFailure is what a run_error says of the end of a run. cutOff is set when the platform cut the run off in the
// middle of a turn: its container or its sandbox was lost.
type runFailure struct {
	code   string
	cutOff bool
}

// failureKey carries the runFailure of a failure recorded after its transition.
type failureKey struct{}

// withFailureCode makes a failed transition in ctx carry code.
func withFailureCode(ctx context.Context, code string) context.Context {
	return withFailure(ctx, runFailure{code: code})
}

// withFailure makes a failed transition in ctx carry f.
func withFailure(ctx context.Context, f runFailure) context.Context {
	return context.WithValue(ctx, failureKey{}, f)
}

// failureOf is the failure withFailure put in ctx.
func failureOf(ctx context.Context) (runFailure, bool) {
	f, ok := ctx.Value(failureKey{}).(runFailure)
	return f, ok
}

// lastRunError is a failed run's latest run_error, or the zero value for any
// other run. A failure in ctx stands for a run_error not yet written.
func (r *PostgresRepository) lastRunError(ctx context.Context, run Run) (runFailure, error) {
	if run.State != RunStateFailed {
		return runFailure{}, nil
	}
	if f, ok := failureOf(ctx); ok {
		return f, nil
	}
	var f runFailure
	err := r.pool.QueryRow(ctx, `
		SELECT coalesce(payload->>'code', ''), payload->'cut_off' IS NOT DISTINCT FROM 'true'::jsonb FROM run_events
		WHERE  run_id = $1 AND event_type = 'run_error'
		ORDER  BY sequence_no DESC LIMIT 1`, run.ID).Scan(&f.code, &f.cutOff)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return runFailure{}, fmt.Errorf("read last run error: %w", err)
	}
	return f, nil
}

// AssignInstance moves a claimed run to starting on the instance instanceID. The claim token stops a
// worker whose claim went stale from assigning a run that another worker now holds.
func (r *PostgresRepository) AssignInstance(ctx context.Context, runID string, claimedAt time.Time, instanceID string) error {
	now := time.Now().UTC()
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		tag, err := r.pool.Exec(ctx, `
			UPDATE runs SET state=$1, instance_id=$2, started_at=$3, updated_at=$3, wait_for=NULL, waiting_since=NULL
			WHERE id=$4 AND state=$5 AND claimed_at=$6`,
			string(RunStateStarting), instanceID, now, runID, string(RunStatePending), claimToken(claimedAt),
		)
		if err != nil {
			return fmt.Errorf("assign instance: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrConflict
		}
		run, err := r.GetRun(ctx, runID)
		if err != nil {
			return err
		}
		return events.Publish(ctx, r.pool, runEvent(events.RunPlaced, *run, newRunEntity(*run), "state", "instance_id"))
	})
}

// ClaimPendingRuns claims up to limit due pending runs with SKIP LOCKED, the longest due first, then the oldest.
// The runs are picked in a CTE, which runs once: a subquery may run again for each row, and then locks runs past limit.
// A released run has a later not_before, so runs that cannot start do not hold the others back.
// An agent's due runs are claimed in line, and no more of them than its total of live runs has places left.
// It claims none while new runs are paused.
// The claim time now is the token that AssignInstance and ReleaseRunClaim check.
func (r *PostgresRepository) ClaimPendingRuns(ctx context.Context, limit int, now time.Time) ([]Run, error) {
	rows, err := r.pool.Query(ctx, `
		WITH due AS MATERIALIZED (
		    SELECT q.id FROM runs q
		    JOIN   agent_types qa ON qa.id = q.agent_type_id
		    JOIN   (SELECT d.id, row_number() OVER (PARTITION BY d.agent_type_id ORDER BY `+lineAtSQL("d")+`, d.id) AS place
		            FROM   runs d
		            WHERE  d.state = 'pending' AND d.claimed_at IS NULL AND d.not_before <= $2 AND d.deleted_at IS NULL) l ON l.id = q.id
		    WHERE  q.state = 'pending' AND q.claimed_at IS NULL AND q.not_before <= $2 AND q.deleted_at IS NULL
		    AND    NOT EXISTS (SELECT 1 FROM run_pause WHERE ends_at > now())
		    AND    l.place <= qa.max_concurrent_runs - (SELECT COUNT(*) FROM runs o WHERE o.agent_type_id = q.agent_type_id AND o.state IN (`+liveRunSQLList()+`))
		    ORDER  BY q.not_before, q.created_at
		    LIMIT  $1
		    FOR UPDATE OF q SKIP LOCKED),
		claimed AS (
		    UPDATE runs SET claimed_at = $2, updated_at = $2
		    WHERE  id IN (SELECT id FROM due)
		    RETURNING id, initial_message, initial_tagged, start_failures, start_instance)
		SELECT `+runColumns+`, c.initial_message, c.initial_tagged, c.start_failures, c.start_instance
		FROM runs r JOIN agent_types at ON at.id = r.agent_type_id JOIN claimed c ON c.id = r.id
		ORDER BY r.created_at`,
		limit, claimToken(now))
	if err != nil {
		return nil, fmt.Errorf("claim pending runs: %w", err)
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var msg, tagged, startInstance string
		var failures int
		run, err := scanRun(rows, &msg, &tagged, &failures, &startInstance)
		if err != nil {
			return nil, err
		}
		run.InitialMessage, run.InitialTagged = msg, tagged
		run.StartFailures, run.StartInstance = failures, startInstance
		out = append(out, *run)
	}
	return out, rows.Err()
}

// QueueRun makes a pending run claimable from notBefore. Returns ErrConflict when
// the run is gone or has left pending.
func (r *PostgresRepository) QueueRun(ctx context.Context, runID string, notBefore time.Time) error {
	tag, err := r.pool.Exec(ctx, `UPDATE runs SET not_before = $2 WHERE id = $1 AND state = 'pending'`, runID, notBefore)
	if err != nil {
		return fmt.Errorf("queue run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

// ReleaseRunClaim returns a run claimed at claimedAt to the queue until notBefore, with what it waits for.
// Returns ErrConflict when the run is gone, has moved on, or another worker holds it.
func (r *PostgresRepository) ReleaseRunClaim(ctx context.Context, id string, claimedAt, notBefore time.Time, wait *RunWait) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE runs SET state = 'pending', instance_id = NULL, started_at = NULL,
		       claimed_at = NULL, not_before = $3, updated_at = $4, `+setWaitSQL("$5", "$4")+`
		WHERE  id = $1 AND claimed_at = $2 AND state IN ('pending', 'starting')`,
		id, claimToken(claimedAt), notBefore, time.Now().UTC(), wait,
	)
	if err != nil {
		return fmt.Errorf("release run claim: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

// ReleaseFailedStart is ReleaseRunClaim for an attempt that failed: it also counts the failure, and stores the
// instance that may still hold a session of the run, empty when none may.
func (r *PostgresRepository) ReleaseFailedStart(ctx context.Context, id string, claimedAt, notBefore time.Time, startInstance string) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE runs SET state = 'pending', instance_id = NULL, started_at = NULL,
		       claimed_at = NULL, not_before = $3, updated_at = $4, start_failures = start_failures + 1,
		       start_instance = $5, `+setWaitSQL("$6", "$4")+`
		WHERE  id = $1 AND claimed_at = $2 AND state IN ('pending', 'starting')`,
		id, claimToken(claimedAt), notBefore, time.Now().UTC(), startInstance, &RunWait{Reason: WaitRetry},
	)
	if err != nil {
		return fmt.Errorf("release failed start: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

// ReclaimStaleRunClaims releases pending runs claimed before cutoff by a worker
// that never came back, and returns their IDs. A run a dead worker left in
// starting stays for the stale-run reaper.
func (r *PostgresRepository) ReclaimStaleRunClaims(ctx context.Context, cutoff time.Time) ([]string, error) {
	rows, err := r.pool.Query(ctx, `
		UPDATE runs SET claimed_at = NULL, updated_at = $2
		WHERE  state = 'pending' AND claimed_at < $1
		RETURNING id`, cutoff, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("reclaim stale run claims: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// claimToken rounds t to the microsecond precision Postgres stores, so a claim
// time read back compares equal to the one written.
func claimToken(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }

// MarkRunFailed transitions a run to the failed terminal state and stamps
// completed_at. Unlike SetRunState it is not a compare-and-swap — it cleans
// up a run whose start failed from whatever non-terminal state it reached. Zero
// rows affected (run gone or already ended) is not an error.
func (r *PostgresRepository) MarkRunFailed(ctx context.Context, id string) error {
	now := time.Now().UTC()
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		tag, err := r.pool.Exec(ctx, `
			UPDATE runs SET state=$1, completed_at=$2, updated_at=$2
			WHERE id=$3 AND state IN (`+occupancySQLList()+`)`,
			string(RunStateFailed), now, id,
		)
		if err != nil {
			return fmt.Errorf("mark run failed: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		if err := r.publishState(ctx, id, "", RunStateFailed); err != nil {
			return err
		}
		return r.enqueueGradeJobs(ctx, id)
	})
}

// ReleaseRunDelivery clears delivery_id so the unique key frees up for a retry. Only a
// failed start calls it: that run never started, and a run that did start keeps its key.
func (r *PostgresRepository) ReleaseRunDelivery(ctx context.Context, id string) error {
	if _, err := r.pool.Exec(ctx, `UPDATE runs SET delivery_id=NULL, updated_at=$1 WHERE id=$2`, time.Now().UTC(), id); err != nil {
		return fmt.Errorf("release run delivery: %w", err)
	}
	return nil
}

// DiscardUnqueuedRun fails a run that was never queued and frees its delivery, in one step with the check: QueueRun takes
// the run only while it is pending. A run that failed before it was queued only gives its delivery back.
func (r *PostgresRepository) DiscardUnqueuedRun(ctx context.Context, id string) (bool, error) {
	discarded := false
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		tag, err := r.pool.Exec(ctx, `
			UPDATE runs SET delivery_id=NULL, updated_at=$1
			WHERE id=$2 AND not_before IS NULL AND state IN ('pending', 'failed')`, time.Now().UTC(), id)
		if err != nil {
			return fmt.Errorf("discard unqueued run: %w", err)
		}
		if discarded = tag.RowsAffected() > 0; !discarded {
			return nil
		}
		return r.MarkRunFailed(ctx, id)
	})
	return discarded && err == nil, err
}

// SetRunSummary writes the task summary set-once: the first summary for a run
// wins. A resumed session's first message would otherwise re-summarize and
// clobber the original task label, so the UPDATE only fires while summary IS
// NULL. Zero rows affected (already set, or run gone) is not an error, and
// records no event. The write that sets it records agents.run.summarized.
func (r *PostgresRepository) SetRunSummary(ctx context.Context, runID, summary string) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		tag, err := r.pool.Exec(ctx, `
			UPDATE runs SET summary=$1, updated_at=$2 WHERE id=$3 AND summary IS NULL`,
			summary, time.Now().UTC(), runID,
		)
		if err != nil {
			return fmt.Errorf("set run summary: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		run, err := r.GetRun(ctx, runID)
		if err != nil {
			return err
		}
		return events.Publish(ctx, r.pool, runEvent(events.RunSummarized, *run, newRunEntity(*run), "summary"))
	})
}

// SetRunDelegationJTI stamps the delegation issuance minted for a delegated
// run at start (delegated-agent-identity ADR, Decision 3). Zero rows affected
// (run gone) is not an error — the deferred start-failure cleanup may have
// already removed the row, and revocation is keyed on the JTI the caller holds.
func (r *PostgresRepository) SetRunDelegationJTI(ctx context.Context, runID, jti string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE runs SET delegation_jti=$1, updated_at=$2 WHERE id=$3`,
		jti, time.Now().UTC(), runID,
	)
	if err != nil {
		return fmt.Errorf("set run delegation jti: %w", err)
	}
	return nil
}

// InitRunAgentConfig records the run's agent config digest, model and effort, each when none is set.
// Zero rows affected (run gone) is not an error.
func (r *PostgresRepository) InitRunAgentConfig(ctx context.Context, runID, digest, model string, reasoning effort.Level) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE runs SET agent_config=COALESCE(agent_config, $1), model_id=COALESCE(model_id, NULLIF($2, '')), updated_at=$3,
			reasoning_effort=CASE WHEN agent_config IS NULL THEN $5 ELSE reasoning_effort END
		WHERE id=$4`, digest, model, time.Now().UTC(), runID, string(reasoning))
	if err != nil {
		return fmt.Errorf("init run agent config: %w", err)
	}
	return nil
}

// ListOpenRunModels lists the models that the agent's runs that have not ended were started with.
func (r *PostgresRepository) ListOpenRunModels(ctx context.Context, agentTypeID string) ([]string, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT model_id FROM runs
		WHERE agent_type_id = $1 AND model_id IS NOT NULL AND deleted_at IS NULL AND state IN (`+occupancySQLList()+`)
		ORDER BY model_id`, agentTypeID)
	if err != nil {
		return nil, fmt.Errorf("list the models of open runs: %w", err)
	}
	models, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read the models of open runs: %w", err)
	}
	return models, nil
}

// TerminateRun ends a live run as terminated and marks the run deleted. A run that already ended
// keeps its state. The row and its run_events stay. Returns ErrNotFound for a run already terminated.
func (r *PostgresRepository) TerminateRun(ctx context.Context, id string) (*Run, error) {
	var run *Run
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		live := `state IN (` + occupancySQLList() + `)`
		tag, err := r.pool.Exec(ctx, `
			UPDATE runs SET state = CASE WHEN `+live+` THEN $2 ELSE state END,
			       completed_at = CASE WHEN `+live+` THEN $3 ELSE completed_at END,
			       deleted_at = $3, updated_at = $3
			WHERE id = $1 AND deleted_at IS NULL`,
			id, string(RunStateTerminated), time.Now().UTC())
		if err != nil {
			return fmt.Errorf("terminate run: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if run, err = r.GetRun(ctx, id); err != nil {
			return err
		}
		changed := []string{"deleted_at"}
		if run.State == RunStateTerminated {
			changed = []string{"state", "completed_at", "deleted_at"}
		}
		if err := events.Publish(ctx, r.pool, runEvent(events.RunTerminated, *run, newRunEntity(*run), changed...)); err != nil {
			return err
		}
		// A run that had already ended was queued for grading when it ended.
		if run.State != RunStateTerminated {
			return nil
		}
		return r.enqueueGradeJobs(ctx, id)
	})
	return run, err
}

// CancelRunsByAgentType ends every unfinished run of an agent type. A run that finished its
// turn (idle or completing) completes and any other run fails.
func (r *PostgresRepository) CancelRunsByAgentType(ctx context.Context, agentTypeID string) ([]Run, error) {
	var cancelled []Run
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		var err error
		cancelled, err = r.endRuns(ctx, `
			UPDATE runs
			SET state = CASE WHEN state IN ('idle','completing') THEN 'completed' ELSE 'failed' END,
			    completed_at = $2, updated_at = $2
			WHERE agent_type_id = $1 AND state IN ('pending','starting','active','idle','completing')`,
			agentTypeID, time.Now().UTC())
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("cancel runs for agent type: %w", err)
	}
	return cancelled, nil
}

// endRuns runs a bulk update that moves runs to a terminal state and records the state event of each.
// It returns the ended runs, so each event takes its tenant and agent from its own row.
func (r *PostgresRepository) endRuns(ctx context.Context, update string, args ...any) ([]Run, error) {
	rows, err := r.pool.Query(ctx, `
		WITH ended AS (`+update+` RETURNING *)
		SELECT `+runColumns+` FROM ended r JOIN agent_types at ON at.id = r.agent_type_id`, args...)
	if err != nil {
		return nil, err
	}
	ended, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Run, error) {
		run, scanErr := scanRun(row)
		if scanErr != nil {
			return Run{}, scanErr
		}
		return *run, nil
	})
	if err != nil {
		return nil, err
	}
	// The rows are read before the events are written, which share the transaction's connection.
	ids := make([]string, 0, len(ended))
	for _, run := range ended {
		lastError, err := r.lastRunError(ctx, run)
		if err != nil {
			return nil, err
		}
		if ev, ok := stateEvent("", run, lastError); ok {
			if err := events.Publish(ctx, r.pool, ev); err != nil {
				return nil, err
			}
		}
		ids = append(ids, run.ID)
	}
	if err := r.enqueueGradeJobs(ctx, ids...); err != nil {
		return nil, err
	}
	return ended, nil
}

// occupancySQLList renders the instance-occupying run states as a SQL literal
// list ('pending','starting',...). The states are inlined rather than bound as
// a query parameter so the predicate stays textually identical to the partial
// index idx_runs_active_instance_id, which the planner needs to match it.
func occupancySQLList() string { return sqlStateList(OccupyingRunStates()) }

// liveRunSQLList lists the states counted against an agent's total: the
// instance-occupying states except pending. A pending run has no instance yet.
func liveRunSQLList() string {
	return sqlStateList(slices.DeleteFunc(OccupyingRunStates(), func(s RunState) bool { return s == RunStatePending }))
}

// sqlStateList quotes states for an SQL IN list.
func sqlStateList(states []RunState) string {
	quoted := make([]string, len(states))
	for i, s := range states {
		quoted[i] = "'" + string(s) + "'"
	}
	return strings.Join(quoted, ", ")
}

// activeRunsPerInstanceQuery counts the runs occupying each instance of an agent type.
// Derived from RunState.OccupiesInstance so the SQL can never drift from the states
// the Go code treats as resident on an instance.
//
// Built at init rather than written as a constant on purpose. Spelling the
// states out here would restore the hand-maintained list this change exists to
// remove, and it would be the copy nothing checks: the predicate has to match
// both OccupiesInstance and the idx_runs_active_instance_id partial index, and only generating
// it keeps all three in step. Do not fold it back into a literal.
var activeRunsPerInstanceQuery = fmt.Sprintf(`
		SELECT instance_id, COUNT(*) FROM runs
		WHERE agent_type_id=$1 AND state IN (%s) AND instance_id IS NOT NULL
		GROUP BY instance_id`, occupancySQLList())

// ActiveRunsPerInstance returns an agent's instance-occupying run counts keyed by instance name.
func (r *PostgresRepository) ActiveRunsPerInstance(ctx context.Context, agentTypeID string) (map[string]int, error) {
	rows, err := r.pool.Query(ctx, activeRunsPerInstanceQuery, agentTypeID)
	if err != nil {
		return nil, fmt.Errorf("query active runs per instance: %w", err)
	}
	return collectInstanceCounts(rows)
}

// collectInstanceCounts reads (instance_id, count) rows into a map.
func collectInstanceCounts(rows pgx.Rows) (map[string]int, error) {
	defer rows.Close()
	out := make(map[string]int)
	for rows.Next() {
		var name string
		var count int
		if err := rows.Scan(&name, &count); err != nil {
			return nil, err
		}
		out[name] = count
	}
	return out, rows.Err()
}

// AgentRunCounts counts an agent's pending, starting and active runs.
func (r *PostgresRepository) AgentRunCounts(ctx context.Context, agentTypeID string) (AgentRunCounts, error) {
	var c AgentRunCounts
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE state = 'pending'),
		       COUNT(*) FILTER (WHERE state = 'starting'),
		       COUNT(*) FILTER (WHERE state NOT IN ('pending', 'starting'))
		FROM   runs WHERE agent_type_id = $1 AND state IN (`+occupancySQLList()+`)`,
		agentTypeID).Scan(&c.Pending, &c.Starting, &c.Active)
	if err != nil {
		return AgentRunCounts{}, fmt.Errorf("count agent runs: %w", err)
	}
	return c, nil
}

// StartingRunsPerInstance returns an agent's starting run counts keyed by instance name. A live run assigned
// to its instance after assignedSince also counts, because a run's memory grows after it leaves starting.
func (r *PostgresRepository) StartingRunsPerInstance(ctx context.Context, agentTypeID string, assignedSince time.Time) (map[string]int, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT instance_id, COUNT(*) FROM runs
		WHERE agent_type_id = $1 AND instance_id IS NOT NULL
		AND (state = 'starting' OR (state IN (`+liveRunSQLList()+`) AND started_at > $2))
		GROUP BY instance_id`, agentTypeID, assignedSince)
	if err != nil {
		return nil, fmt.Errorf("query starting runs per instance: %w", err)
	}
	return collectInstanceCounts(rows)
}

// LastRunCompletedAt returns the completion time of the agent's latest completed run, zero when it has none.
// idx_runs_agent_completed serves it.
func (r *PostgresRepository) LastRunCompletedAt(ctx context.Context, agentTypeID string) (time.Time, error) {
	var last *time.Time
	if err := r.pool.QueryRow(ctx, `SELECT max(completed_at) FROM runs WHERE agent_type_id = $1 AND completed_at IS NOT NULL`,
		agentTypeID).Scan(&last); err != nil {
		return time.Time{}, fmt.Errorf("read last completed run: %w", err)
	}
	if last == nil {
		return time.Time{}, nil
	}
	return *last, nil
}

// agentLockKey keys the advisory lock that placement and the scaler take on an agent.
func agentLockKey(agentTypeID string) string { return "agent/" + agentTypeID }

// WithAgentLock runs fn in a transaction that holds the agent's advisory lock.
func (r *PostgresRepository) WithAgentLock(ctx context.Context, agentTypeID string, fn func(ctx context.Context) error) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, agentLockKey(agentTypeID)); err != nil {
			return fmt.Errorf("take agent lock: %w", err)
		}
		return fn(ctx)
	})
}

// grantLockKey keys the advisory lock an agent's configuration and grant change under. It is not agentLockKey:
// placement and the scaler must not wait for the policy service.
func grantLockKey(agentTypeID string) string { return "agent-grant/" + agentTypeID }

// WithGrantLock runs fn holding the agent's grant lock, waiting for it. Calls made with fn's ctx join its transaction.
func (r *PostgresRepository) WithGrantLock(ctx context.Context, agentTypeID string, fn func(ctx context.Context) error) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, grantLockKey(agentTypeID)); err != nil {
			return fmt.Errorf("take agent grant lock: %w", err)
		}
		return fn(ctx)
	})
}

// lockNotAvailable is the Postgres error code of a lock wait that reached lock_timeout.
const lockNotAvailable = "55P03"

// errAgentLockTimeout ends the transaction of a lock wait that timed out, which Postgres has aborted.
var errAgentLockTimeout = errors.New("agent lock wait timed out")

// WaitWithAgentLock runs fn holding the agent's advisory lock, waiting up to timeout for it, and
// reports whether fn ran. A queue of short placement transactions can hold the lock for long
// stretches, and a waiter is granted it between them where a try-lock would keep missing.
func (r *PostgresRepository) WaitWithAgentLock(ctx context.Context, agentTypeID string, timeout time.Duration, fn func(ctx context.Context) error) (bool, error) {
	locked := false
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('lock_timeout', $1, true)`, fmt.Sprintf("%dms", timeout.Milliseconds())); err != nil {
			return fmt.Errorf("set lock timeout: %w", err)
		}
		_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, agentLockKey(agentTypeID))
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == lockNotAvailable {
			return errAgentLockTimeout
		}
		if err != nil {
			return fmt.Errorf("take agent lock: %w", err)
		}
		locked = true
		// The timeout is for the lock wait only, not for the statements fn runs.
		if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout TO DEFAULT`); err != nil {
			return fmt.Errorf("reset lock timeout: %w", err)
		}
		return fn(ctx)
	})
	if errors.Is(err, errAgentLockTimeout) {
		return false, nil
	}
	return locked, err
}

// TouchActiveRun marks an active run as alive for ReapStaleRuns. It writes at most once a minute, so a stream of
// heartbeats costs one row update a minute.
func (r *PostgresRepository) TouchActiveRun(ctx context.Context, id string) error {
	now := time.Now().UTC()
	if _, err := r.pool.Exec(ctx, `UPDATE runs SET updated_at = $2 WHERE id = $1 AND state = $3 AND updated_at < $4`,
		id, now, string(RunStateActive), now.Add(-time.Minute)); err != nil {
		return fmt.Errorf("touch run: %w", err)
	}
	return nil
}

// ReapStaleRuns ends the runs that nothing else will end. A run is only reaped when
// neither runs.updated_at NOR its most recent run_events row is newer than its
// cutoff — events act as a liveness heartbeat, so a long-but-active turn (which
// streams events continuously) is not reaped. Returns the reaped runs in their new
// terminal state, each with its event recorded.
//
//   - active / starting → failed (session-manager died mid-turn)
//   - pending → failed only when never queued (not_before is NULL). A queued run waits
//     for the scheduler without a time limit.
//   - idle → completed after idleLimit (its session never ended it)
func (r *PostgresRepository) ReapStaleRuns(ctx context.Context, staleDuration, activeSilence, idleLimit time.Duration) ([]Run, error) {
	if activeSilence <= 0 || activeSilence > staleDuration {
		activeSilence = staleDuration
	}
	now := time.Now().UTC()
	var reaped []Run
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		var err error
		reaped, err = r.endRuns(ctx, `
			UPDATE runs
			SET state = CASE
				WHEN state IN ('active','starting','pending') THEN 'failed'
				ELSE 'completed'
			END,
			completed_at = $1,
			updated_at   = $1
			WHERE (state IN ('active','starting','idle') OR (state = 'pending' AND not_before IS NULL))
			  AND updated_at < CASE state WHEN 'active' THEN $3::timestamptz WHEN 'idle' THEN $4::timestamptz ELSE $2::timestamptz END
			  AND NOT EXISTS (
			      SELECT 1 FROM run_events e
			      WHERE e.run_id = runs.id
			        AND e.created_at >= CASE runs.state WHEN 'active' THEN $3::timestamptz WHEN 'idle' THEN $4::timestamptz ELSE $2::timestamptz END
			  )`,
			now, now.Add(-staleDuration), now.Add(-activeSilence), now.Add(-idleLimit))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("reap stale runs: %w", err)
	}
	return reaped, nil
}

// EndedRunsWithSandbox returns the ended or deleted runs that still have a sandbox instance. One statement reads the
// run's state and the instance, so a run that still lives, or was just resumed, is not among them.
func (r *PostgresRepository) EndedRunsWithSandbox(ctx context.Context) ([]Run, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+runColumns+`
		FROM runtime_instances i
		JOIN runs r ON r.id = i.run_id AND r.tenant_id = i.tenant_id
		JOIN agent_types at ON at.id = r.agent_type_id
		WHERE i.kind = 'sandbox' AND i.state <> 'lost'
		  AND (r.deleted_at IS NOT NULL OR r.state NOT IN (`+occupancySQLList()+`))`)
	if err != nil {
		return nil, fmt.Errorf("query ended runs with a sandbox: %w", err)
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *run)
	}
	return out, rows.Err()
}

// FinishedRuns returns the idle runs that may end before their idle timeout, the longest idle first: runs a trigger started
// and no person wrote to, idle since before idleBefore, and runs a person stopped and has not written to since, idle since
// before stoppedBefore. A trigger that set an idle timeout of its own wants its runs kept for what may follow, so those come
// last and only when idle since before ownTimeoutBefore.
func (r *PostgresRepository) FinishedRuns(ctx context.Context, idleBefore, stoppedBefore, ownTimeoutBefore time.Time) ([]Run, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+runColumns+`
		FROM runs r JOIN agent_types at ON at.id = r.agent_type_id
		CROSS JOIN LATERAL (SELECT EXISTS (
		    SELECT 1 FROM run_events e
		    WHERE  e.run_id = r.id AND e.event_type = 'turn_stopped' AND e.payload->>'reason' = 'user'
		    AND    NOT EXISTS (SELECT 1 FROM run_messages m WHERE m.run_id = r.id AND m.created_at > e.created_at)) AS by_person) stopped
		WHERE r.state = 'idle' AND r.deleted_at IS NULL
		  AND CASE WHEN stopped.by_person THEN r.updated_at < $4
		           ELSE r.trigger_id IS NOT NULL
		                AND r.updated_at < CASE WHEN r.trigger_idle_timeout_secs IS NULL THEN $1::timestamptz ELSE $3 END
		                AND NOT EXISTS (SELECT 1 FROM run_messages m WHERE m.run_id = r.id AND m.sender_type = $2) END
		ORDER BY r.trigger_idle_timeout_secs IS NOT NULL AND NOT stopped.by_person, r.updated_at, r.id`,
		idleBefore, events.PrincipalUser, ownTimeoutBefore, stoppedBefore)
	if err != nil {
		return nil, fmt.Errorf("query finished runs: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Run, error) {
		run, scanErr := scanRun(row)
		if scanErr != nil {
			return Run{}, scanErr
		}
		return *run, nil
	})
}

// AgentsShortOfPlaces returns the agents whose due runs wait only because the agent has as many runs at work as it may have,
// with how many of its runs have to end for all of them to start. It returns none while new runs are paused.
func (r *PostgresRepository) AgentsShortOfPlaces(ctx context.Context) (map[string]agentShortage, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT q.agent_type_id, q.waiting, l.live - at.max_concurrent_runs AS over
		FROM   (SELECT agent_type_id, COUNT(*) AS waiting FROM runs
		        WHERE  state = 'pending' AND not_before <= now() AND deleted_at IS NULL GROUP BY agent_type_id) q
		JOIN   agent_types at ON at.id = q.agent_type_id
		CROSS  JOIN LATERAL (SELECT COUNT(*) AS live FROM runs o WHERE o.agent_type_id = q.agent_type_id AND o.state IN (`+liveRunSQLList()+`)) l
		WHERE  l.live >= at.max_concurrent_runs
		AND    NOT EXISTS (SELECT 1 FROM run_pause WHERE ends_at > now())`)
	if err != nil {
		return nil, fmt.Errorf("query the agents short of places: %w", err)
	}
	defer rows.Close()
	out := map[string]agentShortage{}
	for rows.Next() {
		var id string
		var short agentShortage
		if err := rows.Scan(&id, &short.Waiting, &short.Over); err != nil {
			return nil, fmt.Errorf("read an agent short of places: %w", err)
		}
		out[id] = short
	}
	return out, rows.Err()
}

// EndRunsWithoutInstance ends the runs of instances that no longer exist. An instance's row is deleted only once its
// container has stopped, so no session-manager is left to end them. A starting run is the scheduler's.
func (r *PostgresRepository) EndRunsWithoutInstance(ctx context.Context, gone ...string) ([]Run, error) {
	if gone == nil {
		gone = []string{}
	}
	return r.endInstanceRuns(ctx, `(instance_id = ANY($2) OR NOT EXISTS (
	    SELECT 1 FROM runtime_instances i WHERE i.id = runs.instance_id AND i.state <> 'lost'))`, gone)
}

// EndRunsOfInstance ends the runs of one instance whose container has stopped, and no others.
func (r *PostgresRepository) EndRunsOfInstance(ctx context.Context, instanceID string) ([]Run, error) {
	return r.endInstanceRuns(ctx, `instance_id = $2`, instanceID)
}

// endInstanceRuns ends the runs on the instances that the condition names by $2: failed in the middle of a turn, else completed.
func (r *PostgresRepository) endInstanceRuns(ctx context.Context, condition string, instances any) ([]Run, error) {
	var ended []Run
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		var err error
		ended, err = r.endRuns(ctx, `
			UPDATE runs
			SET state = CASE WHEN state = 'active' THEN 'failed' ELSE 'completed' END,
			    completed_at = $1, updated_at = $1
			WHERE state IN ('active','idle','completing')
			  AND instance_id <> ''
			  AND `+condition,
			time.Now().UTC(), instances)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("end runs without an instance: %w", err)
	}
	return ended, nil
}

// ── Events ────────────────────────────────────────────────────────────────────

// AppendRunEvent records an event, and the spine event it stands for in the same transaction.
// A caller that also publishes the event sets CreatedAt, so the live stream and a later replay carry the same time.
func (r *PostgresRepository) AppendRunEvent(ctx context.Context, e RunEvent) (int64, error) {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = eventTime()
	}
	load := confirmedSkillLoad(e)
	if load == nil && !recordsActivity[e.EventType] {
		return r.insertRunEvent(ctx, e)
	}
	var seqNo int64
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		var err error
		if seqNo, err = r.insertRunEvent(ctx, e); err != nil {
			return err
		}
		// A failed projection must fail the durable write. PublishEvent still
		// fans out the result and reports the failure to the session manager.
		if load != nil {
			return r.recordSkillInvocation(ctx, e, seqNo, load)
		}
		run, err := r.GetRun(ctx, e.RunID)
		if err != nil {
			return err
		}
		if ev, ok := activityEvent(*run, e); ok {
			return events.Publish(ctx, r.pool, ev)
		}
		return nil
	})
	return seqNo, err
}

func (r *PostgresRepository) insertRunEvent(ctx context.Context, e RunEvent) (int64, error) {
	var seqNo int64
	err := r.pool.QueryRow(ctx, `
		INSERT INTO run_events (run_id, event_type, payload, created_at)
		VALUES ($1,$2,$3,$4)
		RETURNING sequence_no`,
		e.RunID, e.EventType, e.Payload, e.CreatedAt,
	).Scan(&seqNo)
	if err != nil {
		return 0, fmt.Errorf("insert run_event: %w", err)
	}
	return seqNo, nil
}

func (r *PostgresRepository) ListRunEvents(ctx context.Context, runID string, afterSeqNo int64) ([]RunEvent, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT sequence_no, run_id, event_type, payload, created_at
		FROM run_events WHERE run_id=$1 AND sequence_no > $2
		ORDER BY sequence_no ASC`, runID, afterSeqNo)
	if err != nil {
		return nil, fmt.Errorf("query run_events: %w", err)
	}
	defer rows.Close()

	var out []RunEvent
	for rows.Next() {
		var e RunEvent
		if err := rows.Scan(&e.SequenceNo, &e.RunID, &e.EventType, &e.Payload, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ── Messages ──────────────────────────────────────────────────────────────────

// AppendRunMessage records a message and its agents.run.message_received event. A
// message with a chain adds its triggers to the run and keeps the cause with the
// highest chain depth. A message with sources adds them to the run and links it in a
// savepoint. A failed link is returned as
// linkErr, and the message is still recorded.
func (r *PostgresRepository) AppendRunMessage(ctx context.Context, m RunMessage) (linkErr, txErr error) {
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	txErr = storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		// The tenant lock comes before the run's row lock.
		in := linkInput{own: m.Sources, linkRunID: m.LinkRunID, references: m.References}
		var lockErr error
		if in.any() {
			lockErr = r.lockInSavepoint(ctx, m.TenantID)
		}
		var senderID, senderType, senderName *string
		if m.Sender != nil {
			senderID, senderType, senderName = &m.Sender.ID, &m.Sender.Type, &m.Sender.Name
		}
		_, err := r.pool.Exec(ctx, `
			INSERT INTO run_messages (id, run_id, content, created_at, sender_id, sender_type, sender_name)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			m.ID, m.RunID, m.Content, time.Now().UTC(), senderID, senderType, senderName,
		)
		if err != nil {
			return fmt.Errorf("insert run_message: %w", err)
		}
		triggers := append([]string{}, m.Triggers...)
		if m.From != nil {
			triggers = append(triggers, m.From.TriggerID)
		}
		if m.From != nil || len(triggers) > 0 || m.ChainDepth > 0 {
			// The union keeps the run's triggers first, in the order they joined.
			_, err = r.pool.Exec(ctx, `
				UPDATE runs SET
				    trigger_ids = ARRAY(
				        SELECT t FROM unnest(trigger_ids || $2::text[]) WITH ORDINALITY AS u(t, n)
				        WHERE t <> '' GROUP BY t ORDER BY min(n)),
				    caused_by   = CASE WHEN $3::uuid IS NOT NULL AND $4 >= chain_depth THEN $3::uuid ELSE caused_by END,
				    chain_depth = GREATEST(chain_depth, $4)
				WHERE id = $1`,
				m.RunID, triggers, storage.NullIfZero(m.CausedBy), m.ChainDepth)
			if err != nil {
				return fmt.Errorf("record message trigger: %w", err)
			}
		}
		linkErr, err = r.linkAndPublish(ctx, m.TenantID, m.RunID, in, lockErr, func(run Run) events.Event {
			return messageEvent(run, m.From, m.Sources)
		})
		return err
	})
	if txErr != nil {
		return nil, txErr
	}
	return linkErr, nil
}

// RecordSandboxDeleted records agents.sandbox.deleted.v1 for run's sandbox once.
func (r *PostgresRepository) RecordSandboxDeleted(ctx context.Context, run Run) error {
	return events.PublishOnce(ctx, r.pool, run.ID+"|"+dockerruntime.SandboxContainerName(run.ID), sandboxDeletedEvent(run))
}

// ── helpers ───────────────────────────────────────────────────────────────────

type scanner interface {
	Scan(...any) error
}

// agentTypeColumns is the projection scanAgentType expects, in its order.
// Every agent_type read selects it rather than repeating the list: pgx matches
// columns to scan destinations positionally and errors on a count mismatch, so
// a query that drifts from the scanner fails on every row at runtime rather
// than at compile time.
// The last two columns aggregate the agent's environment links, default first,
// and its skill bundle slugs.
const agentTypeColumns = `id, tenant_id, name, slug, description, system_prompt, framework, grant_scopes, max_concurrent_runs, state, model_id, created_at, updated_at, connectivity, connectors, mcp_tools, identity_mode, guardrails, created_by, activated_at, source, COALESCE(resource_uid, ''), resource_generation, COALESCE(repository, ''), COALESCE(idle_timeout_secs, 0), reasoning_effort, run_model_choice, creation_budget, COALESCE(trial_of, ''), ` + factoryOfRow + `,
	repository_content, COALESCE(repository_content, (SELECT d.repository_content FROM agent_defaults d WHERE d.tenant_id = agent_types.tenant_id), true),
	COALESCE((SELECT jsonb_agg(jsonb_build_object('environment_id', ae.environment_id, 'is_default', ae.is_default) ORDER BY ae.is_default DESC, ae.environment_id)
		FROM agent_environments ae WHERE ae.agent_type_id = agent_types.id), '[]'::jsonb),
	ARRAY(SELECT ab.bundle_slug FROM agent_bundles ab WHERE ab.agent_type_id = agent_types.id ORDER BY ab.bundle_slug)`

func scanAgentType(s scanner) (*AgentType, error) {
	var at AgentType
	var state, framework, identityMode string
	var connectivityJSON, connectorsJSON, guardrailsJSON, environmentsJSON []byte
	var activatedAt *time.Time
	err := s.Scan(
		&at.ID, &at.TenantID, &at.Name, &at.Slug, &at.Description, &at.SystemPrompt, &framework,
		&at.GrantScopes, &at.MaxConcurrentRuns, &state, &at.ModelID, &at.CreatedAt, &at.UpdatedAt, &connectivityJSON, &connectorsJSON, &at.MCPTools, &identityMode, &guardrailsJSON, &at.CreatedBy, &activatedAt, &at.Source, &at.ResourceUID, &at.ResourceGeneration, &at.Repository, &at.IdleTimeoutSecs, &at.ReasoningEffort, &at.RunModelChoice, &at.CreationBudget, &at.TrialOf, &at.FactoryID, &at.RepositoryContent, &at.RepositoryContentEffective, &environmentsJSON, &at.Bundles,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan agent_type: %w", err)
	}
	at.State = AgentTypeState(state)
	if activatedAt != nil {
		at.ActivatedAt = *activatedAt
	}
	at.Framework = AgentFramework(framework)
	at.IdentityMode = IdentityMode(identityMode)
	if len(connectivityJSON) > 0 {
		if uErr := json.Unmarshal(connectivityJSON, &at.Connectivity); uErr != nil {
			return nil, fmt.Errorf("unmarshal connectivity: %w", uErr)
		}
	}
	if len(guardrailsJSON) > 0 {
		if uErr := json.Unmarshal(guardrailsJSON, &at.Guardrails); uErr != nil {
			return nil, fmt.Errorf("unmarshal guardrails: %w", uErr)
		}
	}
	if len(connectorsJSON) > 0 {
		if uErr := json.Unmarshal(connectorsJSON, &at.Connectors); uErr != nil {
			return nil, fmt.Errorf("unmarshal connectors: %w", uErr)
		}
	}
	if uErr := json.Unmarshal(environmentsJSON, &at.Environments); uErr != nil {
		return nil, fmt.Errorf("unmarshal environments: %w", uErr)
	}
	return &at, nil
}

// scanRun scans the runColumns, then extra into the given destinations.
func scanRun(s scanner, extra ...any) (*Run, error) {
	var r Run
	var state, identityMode string
	var triggerID, triggerName, triggerKind, deliveryID, traceParent, causedBy, linkChainID *string
	var senderUserID, senderExternalID, senderName, senderMatch, senderProvider, senderUserName *string
	var senderListed bool
	var triggerIdleTimeout *int
	var sourcesJSON []byte
	err := s.Scan(append([]any{
		&r.ID, &r.TenantID, &r.AgentTypeID, &state, &r.InstanceID,
		&r.CreatedBy, &r.StartedAt, &r.CompletedAt, &r.CreatedAt, &r.UpdatedAt,
		&r.Summary, &r.DelegationJTI, &r.AgentConfig, &identityMode, &r.AgentSlug, &r.AgentName,
		&triggerID, &triggerName, &triggerKind, &deliveryID, &r.EnvironmentID, &traceParent,
		&r.DeletedAt, &causedBy, &r.ChainDepth, &r.TriggerIDs, &sourcesJSON,
		&senderUserID, &senderExternalID, &senderName, &senderMatch, &senderProvider, &senderListed, &triggerIdleTimeout, &senderUserName, &linkChainID, &r.Skills, &r.ReasoningEffort, &r.ModelID, &r.modelChoice, &r.RerunOf,
		&r.RecordDeletedAt, &r.RecordKeptDays,
	}, extra...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan run: %w", err)
	}
	r.Sources = []RunSource{}
	if len(sourcesJSON) > 0 {
		if err := json.Unmarshal(sourcesJSON, &r.Sources); err != nil {
			return nil, fmt.Errorf("decode run sources: %w", err)
		}
	}
	r.State = RunState(state)
	r.ModelChosen = r.modelChoice != ""
	r.IdentityMode = IdentityMode(identityMode).OrDefault()
	r.TraceParent = storage.Deref(traceParent)
	r.CausedBy = storage.Deref(causedBy)
	r.LinkChainID = storage.Deref(linkChainID)
	r.TraceID = observability.SampledTraceID(r.TraceParent)
	// The trigger id is what makes the attribution real; a name or delivery
	// without one would be a run claiming automation without naming what
	// automated it, so the whole block hangs off the id being present.
	if triggerID != nil && *triggerID != "" {
		r.StartedBy = &StartedByTrigger{
			TriggerID:   *triggerID,
			TriggerName: storage.Deref(triggerName),
			TriggerKind: storage.Deref(triggerKind),
			DeliveryID:  storage.Deref(deliveryID),

			IdleTimeoutSecs: storage.Deref(triggerIdleTimeout),
		}
		if senderExternalID != nil {
			r.StartedBy.Sender = &RunSender{
				ExternalID: *senderExternalID, Name: storage.Deref(senderName), UserID: storage.Deref(senderUserID),
				UserName: identityclient.ShownPersonName(storage.Deref(senderUserName), storage.Deref(senderUserID)), Match: storage.Deref(senderMatch),
				Provider: storage.Deref(senderProvider), Listed: senderListed,
			}
		}
	}
	r.HandedOver = r.StartedBy.handedOver()
	return &r, nil
}

// SetRunEnvironment records the environment of the run's current sandbox. Nil is the built-in default.
func (r *PostgresRepository) SetRunEnvironment(ctx context.Context, runID string, environmentID *string) error {
	tag, err := r.pool.Exec(ctx, `UPDATE runs SET environment_id=$1, updated_at=$2 WHERE id=$3`, environmentID, time.Now().UTC(), runID)
	if err != nil {
		return fmt.Errorf("set run environment: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func isForeignKeyViolation(err error) bool { return hasSQLState(err, "23503") }

func isUniqueViolation(err error) bool { return hasSQLState(err, "23505") }

// hasSQLState reports whether err wraps a Postgres error with the given SQLSTATE code.
func hasSQLState(err error, code string) bool {
	var pe interface{ SQLState() string }
	return errors.As(err, &pe) && pe.SQLState() == code
}

// CountRunOutcomes counts completed and failed runs finished in [from, to), using
// idx_runs_tenant_completed.
func (r *PostgresRepository) CountRunOutcomes(ctx context.Context, tenantID string, scope RunScope, from, to time.Time) (RunOutcomes, error) {
	query, args := appendScope(`
		SELECT COUNT(*) FILTER (WHERE r.state = 'completed'),
		       COUNT(*) FILTER (WHERE r.state = 'failed')
		FROM runs r JOIN agent_types at ON at.id = r.agent_type_id
		WHERE r.tenant_id = $1 AND r.deleted_at IS NULL
		  AND r.completed_at >= $2 AND r.completed_at < $3
		  AND r.state IN ('completed', 'failed')`,
		[]any{tenantID, from, to}, scope)
	var out RunOutcomes
	err := r.pool.QueryRow(ctx, query, args...).Scan(&out.Completed, &out.Failed)
	if err != nil {
		return RunOutcomes{}, fmt.Errorf("count run outcomes: %w", err)
	}
	return out, nil
}

// finishedRunsSQL selects the runs finished in [$2, $3) with their duration in ms.
// A run that never started counts from its creation. Callers append the scope.
const finishedRunsSQL = `
	SELECT r.state, GREATEST(EXTRACT(EPOCH FROM (r.completed_at - COALESCE(r.started_at, r.created_at))) * 1000, 0) AS ms
	FROM runs r JOIN agent_types at ON at.id = r.agent_type_id
	WHERE r.tenant_id = $1 AND r.deleted_at IS NULL
	  AND r.completed_at >= $2 AND r.completed_at < $3
	  AND r.state IN ('completed', 'failed')`

// RunStats counts the runs in scope created in [from, to) and those a trigger
// started, then the runs finished in it by outcome, duration percentile and
// histogram bucket, then every run in scope by its current state.
func (r *PostgresRepository) RunStats(ctx context.Context, tenantID string, scope RunScope, from, to time.Time) (RunStats, error) {
	var out RunStats
	query, args := appendScope(`
		SELECT COUNT(*), COUNT(r.trigger_id)
		FROM runs r JOIN agent_types at ON at.id = r.agent_type_id
		WHERE r.tenant_id = $1 AND r.deleted_at IS NULL AND r.created_at >= $2 AND r.created_at < $3`,
		[]any{tenantID, from, to}, scope)
	if err := r.pool.QueryRow(ctx, query, args...).Scan(&out.Total, &out.Triggered); err != nil {
		return RunStats{}, fmt.Errorf("count runs: %w", err)
	}

	current, err := r.runStateCounts(ctx, tenantID, scope)
	if err != nil {
		return RunStats{}, err
	}
	out.Current = current

	inner, args := appendScope(finishedRunsSQL, []any{tenantID, from, to}, scope)
	var median, p95, p99, longest float64
	err = r.pool.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE state = 'completed'), COUNT(*) FILTER (WHERE state = 'failed'),
		       COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY ms), 0),
		       COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY ms), 0),
		       COALESCE(percentile_cont(0.99) WITHIN GROUP (ORDER BY ms), 0), COALESCE(MAX(ms), 0)
		FROM (`+inner+`) f`, args...).Scan(&out.Completed, &out.Failed, &median, &p95, &p99, &longest)
	if err != nil {
		return RunStats{}, fmt.Errorf("finished run durations: %w", err)
	}
	// p99 and the longest run round up so no run falls above its own histogram edge.
	d := &out.Durations
	d.MedianMs, d.P95Ms, d.P99Ms, d.LongestMs =
		int64(math.Round(median)), int64(math.Round(p95)), int64(math.Ceil(p99)), int64(math.Ceil(longest))
	d.Buckets = make([]int64, histogramBuckets)
	finished := out.Completed + out.Failed
	if finished == 0 {
		return out, nil
	}
	var rangeMs int64
	rangeMs, d.Capped = histogramRange(finished, d.P99Ms, d.LongestMs)

	args = append(args, rangeMs)
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`
		SELECT CASE WHEN ms > $%[1]d THEN %[2]d ELSE LEAST(width_bucket(ms::numeric, 0, $%[1]d::numeric, %[3]d), %[3]d) END AS bucket, COUNT(*)
		FROM (`+inner+`) f GROUP BY bucket`, len(args), histogramBuckets+1, histogramBuckets), args...)
	if err != nil {
		return RunStats{}, fmt.Errorf("finished run buckets: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var bucket int
		var n int64
		if err := rows.Scan(&bucket, &n); err != nil {
			return RunStats{}, fmt.Errorf("scan finished run buckets: %w", err)
		}
		if bucket > histogramBuckets {
			d.Overflow = n
		} else {
			d.Buckets[bucket-1] = n
		}
	}
	if err := rows.Err(); err != nil {
		return RunStats{}, fmt.Errorf("finished run buckets: %w", err)
	}
	return out, nil
}

// runStateCounts counts every run in scope by agent type and current state, whatever its age.
func (r *PostgresRepository) runStateCounts(ctx context.Context, tenantID string, scope RunScope) (RunStateCounts, error) {
	out := RunStateCounts{ByState: map[RunState]int64{}, LiveByAgentType: map[string]int64{}}
	query, args := appendScope(`
		SELECT r.agent_type_id, r.state, COUNT(*),
		       COALESCE(EXTRACT(EPOCH FROM (now() - MIN(r.started_at))) * 1000, 0)
		FROM runs r JOIN agent_types at ON at.id = r.agent_type_id
		WHERE r.tenant_id = $1 AND r.deleted_at IS NULL`, []any{tenantID}, scope)
	rows, err := r.pool.Query(ctx, query+` GROUP BY r.agent_type_id, r.state`, args...)
	if err != nil {
		return RunStateCounts{}, fmt.Errorf("count runs by state: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var agentTypeID, state string
		var n int64
		var runningMs float64
		if err := rows.Scan(&agentTypeID, &state, &n, &runningMs); err != nil {
			return RunStateCounts{}, fmt.Errorf("scan runs by state: %w", err)
		}
		out.Total += n
		out.ByState[RunState(state)] += n
		if slices.Contains(liveRunStates, RunState(state)) {
			out.Live += n
			out.LiveByAgentType[agentTypeID] += n
			out.LongestLiveMs = max(out.LongestLiveMs, int64(math.Round(runningMs)))
		}
	}
	if err := rows.Err(); err != nil {
		return RunStateCounts{}, fmt.Errorf("count runs by state: %w", err)
	}
	return out, nil
}

// stateStrings converts run states for a text[] query parameter.
func stateStrings(states []RunState) []string {
	out := make([]string, len(states))
	for i, s := range states {
		out[i] = string(s)
	}
	return out
}
