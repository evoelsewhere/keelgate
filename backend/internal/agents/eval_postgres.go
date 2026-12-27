package agents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

const caseColumns = `id, tenant_id, agent_type_id, name, message, prepare_command, check_command, questions, COALESCE(from_run_id, ''), revision,
	seal_state, COALESCE(seal_key, ''), COALESCE(seal_run_id, ''), seal_error, sealed_at, seal_began_at, created_by, created_at, updated_at`

func scanCase(row pgx.CollectableRow) (EvalCase, error) {
	var c EvalCase
	err := row.Scan(&c.ID, &c.TenantID, &c.AgentTypeID, &c.Name, &c.Message, &c.PrepareCommand, &c.CheckCommand, &c.Questions, &c.FromRunID,
		&c.Revision, &c.Folder, &c.SealKey, &c.FolderRunID, &c.FolderError, &c.PreparedAt, &c.folderBegan, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

func (r *PostgresRepository) queryCases(ctx context.Context, where string, args ...any) ([]EvalCase, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+caseColumns+` FROM eval_cases WHERE archived_at IS NULL AND `+where+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("query eval cases: %w", err)
	}
	return pgx.CollectRows(rows, scanCase)
}

// EvalCases are the cases of an agent, oldest first.
func (r *PostgresRepository) EvalCases(ctx context.Context, tenantID, agentTypeID string) ([]EvalCase, error) {
	return r.queryCases(ctx, `tenant_id = $1 AND agent_type_id = $2`, tenantID, agentTypeID)
}

func (r *PostgresRepository) EvalCase(ctx context.Context, tenantID, id string) (*EvalCase, error) {
	found, err := r.queryCases(ctx, `tenant_id = $1 AND id = $2`, tenantID, id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, ErrNotFound
	}
	return &found[0], nil
}

// UnpreparedCases are the cases of every tenant whose folder is to be made or is being made.
func (r *PostgresRepository) UnpreparedCases(ctx context.Context) ([]EvalCase, error) {
	return r.queryCases(ctx, `seal_state IN ('waiting', 'running')`)
}

func (r *PostgresRepository) CreateEvalCase(ctx context.Context, c EvalCase) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		if _, err := r.pool.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "eval_cases/"+c.AgentTypeID); err != nil {
			return fmt.Errorf("lock the cases of an agent: %w", err)
		}
		tag, err := r.pool.Exec(ctx, `
			INSERT INTO eval_cases (id, tenant_id, agent_type_id, name, message, prepare_command, check_command, questions, from_run_id, created_by)
			SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
			WHERE (SELECT COUNT(*) FROM eval_cases WHERE agent_type_id = $3 AND archived_at IS NULL) < $11`,
			c.ID, c.TenantID, c.AgentTypeID, c.Name, c.Message, c.PrepareCommand, c.CheckCommand, c.Questions, storage.NullIfZero(c.FromRunID), c.CreatedBy, maxEvalCases)
		if err != nil {
			return fmt.Errorf("insert eval case: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("%w: an agent has at most %d cases", ErrInvalidEval, maxEvalCases)
		}
		return nil
	})
}

// PutEvalCase writes the content of a case that was read from here, in the revision after the one the caller saw. again
// makes its folder anew. Any edit since c was read is a conflict.
func (r *PostgresRepository) PutEvalCase(ctx context.Context, c EvalCase, saw int, again bool) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE eval_cases SET name = $3, message = $4, prepare_command = $5, check_command = $6, questions = $7, revision = $8, updated_at = now(),
		       seal_state = CASE WHEN $9 THEN 'waiting' ELSE seal_state END, seal_error = CASE WHEN $9 THEN '' ELSE seal_error END,
		       seal_run_id = CASE WHEN $9 THEN NULL ELSE seal_run_id END
		WHERE  tenant_id = $1 AND id = $2 AND revision = $10 AND updated_at = $11 AND archived_at IS NULL AND seal_state <> 'running'
		AND    NOT EXISTS (SELECT 1 FROM eval_trials t WHERE t.agent_type_id = eval_cases.agent_type_id AND t.state IN ('queued', 'running'))`,
		c.TenantID, c.ID, c.Name, c.Message, c.PrepareCommand, c.CheckCommand, c.Questions, c.Revision, again, saw, c.UpdatedAt)
	if err != nil {
		return fmt.Errorf("update eval case: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errCaseChanged
	}
	return nil
}

func (r *PostgresRepository) ArchiveEvalCase(ctx context.Context, tenantID, id string) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE eval_cases SET archived_at = now() WHERE tenant_id = $1 AND id = $2 AND archived_at IS NULL
		AND    NOT EXISTS (SELECT 1 FROM eval_trials t WHERE t.agent_type_id = eval_cases.agent_type_id AND t.state IN ('queued', 'running'))`, tenantID, id)
	if err != nil {
		return fmt.Errorf("archive eval case: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: the case is gone, or a comparison runs", ErrEvalConflict)
	}
	return nil
}

// BeginSeal records the run that prepares a case, and reports false when another worker did.
func (r *PostgresRepository) BeginSeal(ctx context.Context, caseID, runID, key string) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE eval_cases SET seal_state = 'running', seal_run_id = $2, seal_key = $3, seal_error = '', seal_began_at = now() WHERE id = $1 AND seal_state = 'waiting'`, caseID, runID, key)
	if err != nil {
		return false, fmt.Errorf("begin the folder of a case: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *PostgresRepository) SealKept(ctx context.Context, runID string) error {
	tag, err := r.pool.Exec(ctx, `UPDATE eval_cases SET seal_state = 'ready', sealed_at = now() WHERE seal_run_id = $1 AND seal_state = 'running'`, runID)
	if err != nil {
		return fmt.Errorf("record the folder of a case: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

// FailSeal records why the folder of a case is not kept.
func (r *PostgresRepository) FailSeal(ctx context.Context, caseID, message string) error {
	_, err := r.pool.Exec(ctx, `UPDATE eval_cases SET seal_state = 'failed', seal_error = $2 WHERE id = $1 AND seal_state IN ('waiting', 'running')`, caseID, message)
	if err != nil {
		return fmt.Errorf("record a folder that failed: %w", err)
	}
	return nil
}

func (r *PostgresRepository) SealKeyOf(ctx context.Context, runID string) (string, error) {
	var key string
	err := r.pool.QueryRow(ctx, `SELECT seal_key FROM eval_cases WHERE seal_run_id = $1 AND seal_state = 'running'`, runID).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read the case that a run prepares: %w", err)
	}
	return key, nil
}

// SealOutcome is the state of the run that prepares a case, and why it failed.
func (r *PostgresRepository) SealOutcome(ctx context.Context, runID string) (state RunState, message string, err error) {
	err = r.pool.QueryRow(ctx, `
		SELECT r.state, COALESCE((SELECT e.payload->>'message' FROM run_events e WHERE e.run_id = r.id AND e.event_type = 'run_error' ORDER BY e.sequence_no DESC LIMIT 1), '')
		FROM   runs r WHERE r.id = $1`, runID).Scan(&state, &message)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("read the run that prepares a case: %w", err)
	}
	return state, message, nil
}

const trialColumns = `t.id, t.tenant_id, t.agent_type_id, t.before, t.after, t.before_key, t.after_key, t.cases, t.memories, t.grader_model, t.limit_usd::float8, t.state, t.verdict,
	t.case_verdicts, t.stop_reason, t.created_by, t.created_at, t.ended_at,
	COALESCE((SELECT SUM(e.cost_usd) FROM eval_results e WHERE e.trial_id = t.id), 0)::float8, (SELECT COUNT(*) FROM eval_results e WHERE e.trial_id = t.id)`

func (r *PostgresRepository) queryTrials(ctx context.Context, rest string, args ...any) ([]EvalTrial, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+trialColumns+` FROM eval_trials t `+rest, args...)
	if err != nil {
		return nil, fmt.Errorf("query eval trials: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (EvalTrial, error) {
		var t EvalTrial
		err := row.Scan(&t.ID, &t.TenantID, &t.AgentTypeID, &t.Before, &t.After, &t.BeforeKey, &t.AfterKey, &t.Cases, &t.Memories, &t.GraderModel, &t.LimitUSD, &t.State,
			&t.Verdict, &t.Verdicts, &t.StopReason, &t.CreatedBy, &t.CreatedAt, &t.EndedAt, &t.SpentUSD, &t.Runs)
		return t, err
	})
}

// EvalTrials are the latest comparisons of an agent.
func (r *PostgresRepository) EvalTrials(ctx context.Context, tenantID, agentTypeID string, limit int) ([]EvalTrial, error) {
	return r.queryTrials(ctx, `WHERE t.tenant_id = $1 AND t.agent_type_id = $2 ORDER BY t.created_at DESC, t.id LIMIT $3`, tenantID, agentTypeID, limit)
}

func (r *PostgresRepository) EvalTrial(ctx context.Context, tenantID, id string) (*EvalTrial, error) {
	found, err := r.queryTrials(ctx, `WHERE t.tenant_id = $1 AND t.id = $2`, tenantID, id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, ErrNotFound
	}
	return &found[0], nil
}

// OpenEvalTrials are the comparisons of every tenant that have not ended, or whose last run has not, the oldest first.
func (r *PostgresRepository) OpenEvalTrials(ctx context.Context) ([]EvalTrial, error) {
	return r.queryTrials(ctx, `
		WHERE t.state IN ('queued', 'running') OR EXISTS (SELECT 1 FROM eval_results e WHERE e.trial_id = t.id AND e.state IN ('running', 'checking'))
		ORDER BY t.created_at, t.id`)
}

func (r *PostgresRepository) CreateEvalTrial(ctx context.Context, t EvalTrial) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO eval_trials (id, tenant_id, agent_type_id, before, after, before_key, after_key, cases, memories, grader_model, limit_usd, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		t.ID, t.TenantID, t.AgentTypeID, t.Before, t.After, t.BeforeKey, t.AfterKey, t.Cases, append([]TrialMemory{}, t.Memories...), t.GraderModel, t.LimitUSD, t.CreatedBy)
	if isUniqueViolation(err) {
		return fmt.Errorf("%w: a comparison of this agent runs already", ErrEvalConflict)
	}
	if err != nil {
		return fmt.Errorf("insert eval trial: %w", err)
	}
	return nil
}

// EndEvalTrial ends an open comparison, and reports false for one that ended before.
func (r *PostgresRepository) EndEvalTrial(ctx context.Context, t EvalTrial) (bool, error) {
	verdicts := t.Verdicts
	if verdicts == nil {
		verdicts = map[string]CaseVerdict{}
	}
	tag, err := r.pool.Exec(ctx, `
		UPDATE eval_trials SET state = $2, verdict = $3, case_verdicts = $4, stop_reason = $5, ended_at = now() WHERE id = $1 AND state IN ('queued', 'running')`,
		t.ID, string(t.State), string(t.Verdict), verdicts, t.StopReason)
	if err != nil {
		return false, fmt.Errorf("end eval trial: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

const resultColumns = `id, tenant_id, trial_id, case_id, revision, version_key, side, round, run_id, state, passed, output, answers, cost_usd::float8, started_at, ended_at`

// EvalResults are the results of a comparison in the order of their runs.
func (r *PostgresRepository) EvalResults(ctx context.Context, trialID string) ([]EvalResult, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+resultColumns+` FROM eval_results WHERE trial_id = $1 ORDER BY started_at, id`, trialID)
	if err != nil {
		return nil, fmt.Errorf("query eval results: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (EvalResult, error) {
		var e EvalResult
		err := row.Scan(&e.ID, &e.TenantID, &e.TrialID, &e.CaseID, &e.Revision, &e.VersionKey, &e.Side, &e.Round, &e.RunID, &e.State, &e.Passed, &e.Output,
			&e.Answers, &e.CostUSD, &e.StartedAt, &e.EndedAt)
		return e, err
	})
}

// EarlierResults are the latest results of a version on a revision of a case from other comparisons since a time, three
// at most. Only comparisons with the same notes as exceptTrial count: a run may pass a case because of one.
func (r *PostgresRepository) EarlierResults(ctx context.Context, caseID string, revision int, versionKey, exceptTrial string, since time.Time) ([]bool, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT e.passed FROM eval_results e JOIN eval_trials t ON t.id = e.trial_id JOIN eval_trials this ON this.id = $4
		WHERE  e.case_id = $1 AND e.revision = $2 AND e.version_key = $3 AND e.trial_id <> $4 AND e.state = 'done' AND e.ended_at > $5
		AND    t.memories @> this.memories AND t.memories <@ this.memories
		ORDER  BY e.ended_at DESC LIMIT $6`, caseID, revision, versionKey, exceptTrial, since, evalTries)
	if err != nil {
		return nil, fmt.Errorf("query earlier eval results: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[bool])
}

// BeginEvalResult records a run that is about to start. It reports false when another run of any comparison is open, or
// this one has ended.
func (r *PostgresRepository) BeginEvalResult(ctx context.Context, e EvalResult) (bool, error) {
	begun := false
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		if _, err := r.pool.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('eval_results', 0))`); err != nil {
			return fmt.Errorf("lock the runs of comparisons: %w", err)
		}
		tag, err := r.pool.Exec(ctx, `
			INSERT INTO eval_results (id, tenant_id, trial_id, case_id, revision, version_key, side, round, run_id)
			SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9
			WHERE  NOT EXISTS (SELECT 1 FROM eval_results WHERE state IN ('running', 'checking'))
			AND    EXISTS (SELECT 1 FROM eval_trials WHERE id = $3 AND state IN ('queued', 'running'))`,
			e.ID, e.TenantID, e.TrialID, e.CaseID, e.Revision, e.VersionKey, string(e.Side), string(e.Round), e.RunID)
		if err != nil {
			return fmt.Errorf("insert eval result: %w", err)
		}
		if begun = tag.RowsAffected() > 0; !begun {
			return nil
		}
		if _, err = r.pool.Exec(ctx, `UPDATE eval_trials SET state = 'running' WHERE id = $1 AND state = 'queued'`, e.TrialID); err != nil {
			return fmt.Errorf("start eval trial: %w", err)
		}
		return nil
	})
	return begun, err
}

// ClaimEvalResult takes a run that finished for its check, and reports false when another worker did.
func (r *PostgresRepository) ClaimEvalResult(ctx context.Context, id string) (bool, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE eval_results SET state = 'checking', ended_at = now() WHERE id = $1 AND state = 'running'`, id)
	if err != nil {
		return false, fmt.Errorf("claim eval result: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *PostgresRepository) EndEvalResult(ctx context.Context, e EvalResult) error {
	answers := e.Answers
	if answers == nil {
		answers = []CaseAnswer{}
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE eval_results SET state = $2, passed = $3, output = $4, answers = $5, cost_usd = $6, questions_usd = $7, ended_at = now() WHERE id = $1 AND state IN ('running', 'checking')`,
		e.ID, string(e.State), e.Passed, e.Output, answers, e.CostUSD, e.questionsUSD)
	if err != nil {
		return fmt.Errorf("end eval result: %w", err)
	}
	return nil
}

// TrialMemories are the notes that a run of a comparison works with, in the versions of the comparison: those it starts with,
// and with no Given those that it can search for.
func (r *PostgresRepository) TrialMemories(ctx context.Context, runID string) ([]GivenMemory, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT m.id, COALESCE(m.agent_type_id, ''), COALESCE(m.repository, ''), v.version, v.version <> m.version, m.state, m.trust, v.text, v.reason, v.sources,
		       CASE WHEN (n.note->>'start')::boolean THEN 'start' ELSE '' END, e.started_at
		FROM   eval_results e JOIN eval_trials t ON t.id = e.trial_id
		CROSS  JOIN LATERAL jsonb_array_elements(t.memories) WITH ORDINALITY AS n(note, place)
		JOIN   memories m ON m.id = n.note->>'id'
		JOIN   memory_versions v ON v.memory_id = m.id AND v.version = (n.note->>'version')::int
		WHERE  e.run_id = $1 ORDER BY n.place`, runID)
	if err != nil {
		return nil, fmt.Errorf("query the memories of a comparison: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (GivenMemory, error) {
		var g GivenMemory
		err := row.Scan(&g.ID, &g.AgentTypeID, &g.Repository, &g.Version, &g.ChangedSince, &g.State, &g.Trust, &g.Text, &g.Reason, &g.Sources, &g.Given, &g.GivenAt)
		return g, err
	})
}

func (r *PostgresRepository) TriedRun(ctx context.Context, runID string) (triedRun, error) {
	var out triedRun
	err := r.pool.QueryRow(ctx, `
		SELECT CASE e.side WHEN 'before' THEN t.before ELSE t.after END, COALESCE(c.seal_key, '')
		FROM   eval_results e JOIN eval_trials t ON t.id = e.trial_id JOIN eval_cases c ON c.id = e.case_id
		WHERE  e.run_id = $1`, runID).Scan(&out.Version, &out.SealKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, fmt.Errorf("%w: no comparison has this run", ErrNotFound)
	}
	if err != nil {
		return out, fmt.Errorf("read what a run tries: %w", err)
	}
	return out, nil
}

// WorkWaits reports whether a run of an agent at work waits for its start. A run that waits behind other runs of its own
// agent does not count: it could not start on an empty host either.
func (r *PostgresRepository) WorkWaits(ctx context.Context) (bool, error) {
	var waits bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM runs r JOIN agent_types a ON a.id = r.agent_type_id
		               WHERE r.state = 'pending' AND r.deleted_at IS NULL AND r.not_before IS NOT NULL AND a.trial_of IS NULL
		               AND   (SELECT COUNT(*) FROM runs o WHERE o.agent_type_id = a.id AND o.state IN (`+liveRunSQLList()+`)) < a.max_concurrent_runs)`).Scan(&waits)
	if err != nil {
		return false, fmt.Errorf("look for work that waits: %w", err)
	}
	return waits, nil
}

// EvalGateOf is the gate of an agent, off when none is set.
func (r *PostgresRepository) EvalGateOf(ctx context.Context, agentTypeID string) (EvalGate, error) {
	gate := GateOff
	err := r.pool.QueryRow(ctx, `SELECT gate FROM eval_gates WHERE agent_type_id = $1`, agentTypeID).Scan(&gate)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("read eval gate: %w", err)
	}
	return gate, nil
}

func (r *PostgresRepository) SetEvalGate(ctx context.Context, tenantID, agentTypeID string, gate EvalGate, by string) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO eval_gates (agent_type_id, tenant_id, gate, updated_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (agent_type_id) DO UPDATE SET gate = EXCLUDED.gate, updated_by = EXCLUDED.updated_by, updated_at = now()`, agentTypeID, tenantID, string(gate), by)
	if err != nil {
		return fmt.Errorf("write eval gate: %w", err)
	}
	return nil
}

// VerdictOn is the verdict of the latest finished comparison that tried a version of an agent, "" for none.
func (r *PostgresRepository) VerdictOn(ctx context.Context, agentTypeID, versionKey string) (TrialVerdict, error) {
	var v TrialVerdict
	err := r.pool.QueryRow(ctx, `
		SELECT verdict FROM eval_trials WHERE agent_type_id = $1 AND after_key = $2 AND state = 'done' ORDER BY ended_at DESC LIMIT 1`, agentTypeID, versionKey).Scan(&v)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("read the verdict on a version: %w", err)
	}
	return v, nil
}

// GetTrialAgent is the hidden agent that tries versions of another one.
func (r *PostgresRepository) GetTrialAgent(ctx context.Context, parentID string) (*AgentType, error) {
	return scanAgentType(r.pool.QueryRow(ctx, `SELECT `+agentTypeColumns+` FROM agent_types WHERE trial_of = $1 AND deleted_at IS NULL`, parentID))
}

// AgentHasRoom is false for an agent with as many live runs as it may have. The run of a preparation would wait behind them.
func (r *PostgresRepository) AgentHasRoom(ctx context.Context, agentTypeID string) (bool, error) {
	var room bool
	err := r.pool.QueryRow(ctx, `
		SELECT NOT EXISTS (SELECT 1 FROM agent_types a WHERE a.id = $1 AND a.deleted_at IS NULL
		                   AND (SELECT COUNT(*) FROM runs o WHERE o.agent_type_id = a.id AND o.state IN (`+liveRunSQLList()+`)) >= a.max_concurrent_runs)`, agentTypeID).Scan(&room)
	if err != nil {
		return false, fmt.Errorf("look for room in an agent: %w", err)
	}
	return room, nil
}

// WorksSince is when a run got its first message after the command before it, nil while that has not ended.
func (r *PostgresRepository) WorksSince(ctx context.Context, runID string) (*time.Time, error) {
	var since time.Time
	err := r.pool.QueryRow(ctx, `SELECT beat_at FROM run_checks WHERE run_id = $1 AND state = $2`, runID, string(checkWork)).Scan(&since)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read since when a trial works: %w", err)
	}
	return &since, nil
}

// EndEvalsOf stops the open comparison of an agent that is deleted and takes its cases away, whose folders the sweep then
// removes. What the comparisons found stays.
func (r *PostgresRepository) EndEvalsOf(ctx context.Context, agentTypeID string) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		for _, q := range []string{
			`UPDATE eval_trials SET state = 'stopped', stop_reason = 'The agent was deleted.', ended_at = now() WHERE agent_type_id = $1 AND state IN ('queued', 'running')`,
			`UPDATE eval_cases SET archived_at = now() WHERE agent_type_id = $1 AND archived_at IS NULL`,
			`DELETE FROM eval_gates WHERE agent_type_id = $1`,
		} {
			if _, err := r.pool.Exec(ctx, q, agentTypeID); err != nil {
				return fmt.Errorf("end the evals of an agent: %w", err)
			}
		}
		return nil
	})
}
