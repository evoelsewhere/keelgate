package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// recordsPG is a tenant with one agent, for the tests of the deletion of run records.
type recordsPG struct {
	*testing.T
	r      *PostgresRepository
	tenant string
	agent  AgentType
}

func newRecordsPG(t *testing.T) *recordsPG {
	r, tenant := testRunRepo(t)
	p := &recordsPG{T: t, r: r, tenant: tenant, agent: seedRunAgentType(t, r, tenant, IdentityModeAutonomous)}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM grade_jobs WHERE tenant_id = $1`,
			`WITH gone AS (DELETE FROM graders WHERE tenant_id = $1 RETURNING current_version) DELETE FROM grader_versions WHERE version IN (SELECT current_version FROM gone)`,
			`DELETE FROM memories WHERE tenant_id = $1`,
			`DELETE FROM eval_trials WHERE tenant_id = $1`, `DELETE FROM eval_cases WHERE tenant_id = $1`,
			`DELETE FROM trigger_pending_deliveries WHERE tenant_id = $1`, `DELETE FROM inference_usage WHERE tenant_id = $1`,
		} {
			_, _ = r.pool.Exec(context.Background(), q, tenant)
		}
		_, _ = r.pool.Exec(context.Background(), `DELETE FROM platform_settings WHERE key = 'run_record_days'`)
	})
	p.setting("null")
	return p
}

func (p *recordsPG) exec(sql string, args ...any) {
	p.Helper()
	if _, err := p.r.pool.Exec(context.Background(), sql, args...); err != nil {
		p.Fatalf("%s: %v", sql, err)
	}
}

// setting saves the days as the console does, and "null" as nothing saved.
func (p *recordsPG) setting(value string) {
	p.Helper()
	p.exec(`INSERT INTO platform_settings (key, value) VALUES ('run_record_days', NULLIF($1, 'null')::jsonb) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, value)
}

// run seeds a run in state with a record of two messages and five events, that ended days ago when its state is an end.
func (p *recordsPG) run(state RunState, days int) string {
	p.Helper()
	id := uuid.NewString()
	if _, _, err := p.r.CreateRun(context.Background(), Run{ID: id, TenantID: p.tenant, AgentTypeID: p.agent.ID, CreatedBy: "user-1", InitialMessage: "Review it"}); err != nil {
		p.Fatal(err)
	}
	p.exec(`UPDATE runs SET state = $2, created_at = now() - make_interval(days => $3 + 1), updated_at = now() - make_interval(days => $3),
		completed_at = CASE WHEN $4 THEN now() - make_interval(days => $3) END WHERE id = $1`, id, string(state), days, state.Terminal())
	p.exec(`INSERT INTO run_messages (id, run_id, content) SELECT gen_random_uuid()::text, $1, 'more' FROM generate_series(1, 2)`, id)
	p.exec(`INSERT INTO run_events (run_id, event_type, payload) VALUES ($1, 'human_message', '{"content":"Review it"}'), ($1, 'run_state', '{"state":"active"}'),
		($1, 'tool_result', '{"content":"source code"}'), ($1, 'run_error', '{"code":"agent_error","message":"broke"}'), ($1, 'message_complete', '{}')`, id)
	return id
}

// left is what is stored of a run: the types of its events, its messages, and the mark as its days, 0 without one.
func (p *recordsPG) left(id string) string {
	p.Helper()
	var types []string
	var messages, days int
	if err := p.r.pool.QueryRow(context.Background(), `
		SELECT ARRAY(SELECT event_type FROM run_events WHERE run_id = r.id ORDER BY sequence_no), (SELECT COUNT(*) FROM run_messages WHERE run_id = r.id),
		       CASE WHEN record_deleted_at IS NULL THEN 0 ELSE record_kept_days END FROM runs r WHERE id = $1`, id).Scan(&types, &messages, &days); err != nil {
		p.Fatal(err)
	}
	return fmt.Sprintf("%s, %d messages, mark %d", strings.Join(types, " "), messages, days)
}

const (
	wholeRecord   = "human_message run_state tool_result run_error message_complete, 2 messages, mark 0"
	deletedRecord = "run_state run_error, 0 messages, mark 30"
)

func (p *recordsPG) want(name, id, want string) {
	p.Helper()
	if got := p.left(id); got != want {
		p.Errorf("%s: %s, want %s", name, got, want)
	}
}

// sweep deletes until nothing more is found.
func (p *recordsPG) sweep(operatorDays *int) error {
	p.Helper()
	for {
		if b, err := p.r.DeleteRunRecords(context.Background(), operatorDays); err != nil || !b.More {
			return err
		}
	}
}

// Nothing is deleted while the setting is off or cannot be read as a number of days that may be saved.
func TestPostgres_RunRecordsKeptWithoutTheSetting(t *testing.T) {
	p := newRecordsPG(t)
	old := p.run(RunStateCompleted, 4000)
	for value, fails := range map[string]bool{"null": false, "0": false, "3": true, "-5": true, `"30"`: true, "30.5": true, "{}": true, "9999": true} {
		p.setting(value)
		if err := p.sweep(nil); (err != nil) != fails {
			t.Errorf("setting %s: %v, want an error %v", value, err, fails)
		}
		p.want("setting "+value, old, wholeRecord)
	}
	p.exec(`DELETE FROM platform_settings WHERE key = 'run_record_days'`)
	if err := p.sweep(nil); err != nil {
		t.Errorf("no row: %v", err)
	}
	p.setting("30")
	if err := p.sweep(new(0)); err != nil {
		t.Errorf("0 in a file: %v", err)
	}
	if err := p.sweep(new(3)); err == nil {
		t.Error("3 days in a file were taken")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.r.DeleteRunRecords(ctx, nil); err == nil {
		t.Error("a database that does not answer is no error")
	}
	p.want("with the setting on and a file that says 0", old, wholeRecord)
}

// Age counts from the end of a run. A run that has not ended keeps its record whatever its age, and what a run cost, its
// row and its first message stay.
func TestPostgres_RunRecordsDeleted(t *testing.T) {
	p := newRecordsPG(t)
	ctx := context.Background()
	kept := map[string]string{"ended 29 days ago": p.run(RunStateCompleted, 29)}
	for _, s := range OccupyingRunStates() {
		kept[string(s)] = p.run(s, 400)
	}
	// Nothing ends a run without its time, so what one means is not known.
	noEnd := p.run(RunStateFailed, 400)
	p.exec(`UPDATE runs SET completed_at = NULL WHERE id = $1`, noEnd)
	kept["ended at no known time"] = noEnd
	gone := map[string]string{}
	for _, s := range terminalRunStates() {
		gone[string(s)] = p.run(s, 31)
	}
	removed := p.run(RunStateCompleted, 31)
	p.exec(`UPDATE runs SET deleted_at = now() WHERE id = $1`, removed)
	gone["taken out of the lists"] = removed
	failed := gone[string(RunStateFailed)]
	p.exec(`INSERT INTO inference_usage (id, tenant_id, run_id, principal_id, principal_type, model_id, status, estimated_cost_usd)
		VALUES ($1, $2, $3, 'agent:reviewer', 'AGENT', 'm', 'success', 1.5)`, uuid.NewString(), p.tenant, failed)
	before, err := p.r.GetRun(ctx, failed)
	if err != nil {
		t.Fatal(err)
	}

	p.setting("30")
	if err = p.sweep(nil); err != nil {
		t.Fatal(err)
	}
	for name, id := range kept {
		p.want(name, id, wholeRecord)
	}
	for name, id := range gone {
		p.want(name, id, deletedRecord)
	}
	after, err := p.r.GetRun(ctx, failed)
	if err != nil || after.RecordDeletedAt == nil || after.RecordKeptDays != 30 || !after.UpdatedAt.Equal(before.UpdatedAt) || after.State != before.State {
		t.Errorf("run = %+v, %v; want the mark and nothing else changed", after, err)
	}
	if usage, err := p.r.RunUsageTotals(ctx, p.tenant, []string{failed}); err != nil || usage[failed].CostUSD != 1.5 {
		t.Errorf("cost = %+v, %v; want 1.5", usage[failed], err)
	}
	if f, err := p.r.lastRunError(ctx, *after); err != nil || f.code != "agent_error" {
		t.Errorf("why it failed = %+v, %v", f, err)
	}
	if m, err := p.r.FirstMessage(ctx, failed); err != nil || m.Content != "Review it" || !m.RecordDeleted {
		t.Errorf("first message = %+v, %v; want it, and that the record is gone", m, err)
	}
	if content, deleted, err := p.r.FirstRunMessage(ctx, failed); err != nil || content != "" || !deleted {
		t.Errorf("first message of the record = %q, %v, %v; want that it was deleted", content, deleted, err)
	}

	// The mark keeps the days of its moment, and a run is swept once.
	p.setting("7")
	if err = p.sweep(nil); err != nil {
		t.Fatal(err)
	}
	p.want("after a shorter time", failed, deletedRecord)
	p.want("29 days old, after a shorter time", kept["ended 29 days ago"], strings.Replace(deletedRecord, "30", "7", 1))
}

// A run waits while something unfinished reads its record, and goes once that is done.
func TestPostgres_RunRecordsWait(t *testing.T) {
	p := newRecordsPG(t)
	graded, sealing, checked, lost, proposed := p.run(RunStateCompleted, 60), p.run(RunStateCompleted, 60), p.run(RunStateIdle, 60), p.run(RunStateFailed, 60), p.run(RunStateCompleted, 60)
	p.exec(`UPDATE runs SET state = 'completed', completed_at = now() - interval '60 days' WHERE id = $1`, checked)
	grader := uuid.NewString()
	p.exec(`INSERT INTO grader_versions (version, spec) VALUES ($1, '{}')`, grader)
	p.exec(`INSERT INTO graders (id, tenant_id, name, agent_type_id, description, current_version, resource_uid, resource_generation) VALUES ($1, $2, 'g', $3, 'd', $1, 'u', 1)`, grader, p.tenant, p.agent.ID)
	p.exec(`INSERT INTO grade_jobs (id, tenant_id, grader_id, version, run_id, kind, run_after) VALUES ($1, $2, $3, $3, $4, 'grade', now())`, uuid.NewString(), p.tenant, grader, graded)
	p.exec(`INSERT INTO eval_cases (id, tenant_id, agent_type_id, name, message, check_command, seal_state, seal_run_id, created_by) VALUES ($1, $2, $3, 'c', 'm', 'true', 'running', $4, 'u')`,
		"case-"+p.tenant, p.tenant, p.agent.ID, sealing)
	p.exec(`INSERT INTO eval_trials (id, tenant_id, agent_type_id, before, after, before_key, after_key, cases, limit_usd, created_by) VALUES ($1, $2, $3, '{}', '{}', 'b', 'a', '[]', 1, 'u')`,
		"trial-"+p.tenant, p.tenant, p.agent.ID)
	p.exec(`INSERT INTO eval_results (id, tenant_id, trial_id, case_id, revision, version_key, side, round, run_id, state) VALUES ($1, $2, $3, $4, 1, 'b', 'before', 'base', $5, 'checking')`,
		"result-"+p.tenant, p.tenant, "trial-"+p.tenant, "case-"+p.tenant, checked)
	p.exec(`INSERT INTO trigger_pending_deliveries (id, tenant_id, trigger_id, delivery_id, fields) VALUES ($1, $2, 't', 'd', jsonb_build_object('$lost_run', $3::text))`, uuid.NewString(), p.tenant, lost)
	p.exec(`INSERT INTO memories (id, tenant_id, agent_type_id, state, trust, run_id, expires_at) VALUES ($1, $2, $3, 'proposed', 'agent', $4, now() + interval '90 days')`, uuid.NewString(), p.tenant, p.agent.ID, proposed)

	p.setting("30")
	if err := p.sweep(nil); err != nil {
		t.Fatal(err)
	}
	waits := map[string]string{"a grade": graded, "the folder of a case": sealing, "the check of a comparison": checked, "a second attempt": lost, "a proposal": proposed}
	for name, id := range waits {
		p.want("waits for "+name, id, wholeRecord)
	}

	p.exec(`DELETE FROM grade_jobs WHERE run_id = $1`, graded)
	p.exec(`UPDATE eval_cases SET seal_state = 'ready' WHERE tenant_id = $1`, p.tenant)
	p.exec(`UPDATE eval_results SET state = 'done' WHERE tenant_id = $1`, p.tenant)
	p.exec(`DELETE FROM trigger_pending_deliveries WHERE tenant_id = $1`, p.tenant)
	p.exec(`UPDATE memories SET state = 'active' WHERE tenant_id = $1`, p.tenant)
	if err := p.sweep(nil); err != nil {
		t.Fatal(err)
	}
	for name, id := range waits {
		p.want("after "+name, id, deletedRecord)
	}
}

// A process that stops in the middle of a batch leaves every record whole, without a mark.
func TestPostgres_RunRecordsStopInTheMiddle(t *testing.T) {
	p := newRecordsPG(t)
	old := p.run(RunStateCompleted, 60)
	p.setting("30")
	stopped := errors.New("stopped")
	err := storage.WithTransaction(context.Background(), p.r.pool, func(ctx context.Context, _ pgx.Tx) error {
		if b, err := p.r.DeleteRunRecords(ctx, nil); err != nil || b.Runs == 0 {
			t.Errorf("batch = %+v, %v", b, err)
		}
		return stopped
	})
	if !errors.Is(err, stopped) {
		t.Fatal(err)
	}
	p.want("after the stop", old, wholeRecord)
	if err := p.sweep(nil); err != nil {
		t.Fatal(err)
	}
	p.want("after the next sweep", old, deletedRecord)
}

// Replicas that sweep at once share the work or leave it to one of them, a run that another transaction holds is skipped,
// and a batch is bounded.
func TestPostgres_RunRecordsManyAtOnce(t *testing.T) {
	p := newRecordsPG(t)
	ctx := context.Background()
	runs := make([]string, recordBatchRuns+20)
	for i := range runs {
		runs[i] = p.run(RunStateCompleted, 60)
	}
	p.setting("30")
	held, err := p.r.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = held.Exec(ctx, `SELECT 1 FROM runs WHERE id = $1 FOR UPDATE`, runs[0]); err != nil {
		t.Fatal(err)
	}
	if b, err := p.r.DeleteRunRecords(ctx, nil); err != nil || b.Runs != recordBatchRuns || !b.More {
		t.Errorf("first batch = %+v, %v; want %d runs and more", b, err, recordBatchRuns)
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			for range 5 {
				if _, err := p.r.DeleteRunRecords(ctx, nil); err != nil {
					t.Errorf("DeleteRunRecords: %v", err)
				}
			}
		})
	}
	wg.Wait()
	p.want("the run another transaction holds", runs[0], wholeRecord)
	if err = held.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err = p.sweep(nil); err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(runs, func(id string) bool { return p.left(id) != deletedRecord }); i >= 0 {
		t.Errorf("run %d: %s, want every record deleted", i, p.left(runs[i]))
	}

	// One long run ends its batch, so a batch holds no more rows than that run beyond the bound.
	long, next := p.run(RunStateCompleted, 61), p.run(RunStateCompleted, 60)
	p.exec(`INSERT INTO run_events (run_id, event_type) SELECT $1, 'tool_use' FROM generate_series(1, $2::int)`, long, recordBatchRows)
	if b, err := p.r.DeleteRunRecords(ctx, nil); err != nil || b.Runs != 1 || !b.More {
		t.Errorf("batch of a long run = %+v, %v; want it alone and more", b, err)
	}
	p.want("the run after a long one", next, wholeRecord)
}

// A change of the setting waits for the batch at work, and holds for the next one.
func TestPostgres_RunRecordsSettingChanged(t *testing.T) {
	p := newRecordsPG(t)
	ctx := context.Background()
	p.run(RunStateCompleted, 60)
	p.setting("30")
	err := storage.WithTransaction(ctx, p.r.pool, func(ctx context.Context, _ pgx.Tx) error {
		if _, err := p.r.DeleteRunRecords(ctx, nil); err != nil {
			return err
		}
		other, err := p.r.pool.Begin(context.Background())
		if err != nil {
			return err
		}
		defer func() { _ = other.Rollback(context.Background()) }()
		_, err = other.Exec(context.Background(), `SELECT 1 FROM platform_settings WHERE key = 'run_record_days' FOR UPDATE NOWAIT`)
		if err == nil {
			t.Error("the setting could change while a batch deletes by it")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	later := p.run(RunStateCompleted, 60)
	p.setting("0")
	if err := p.sweep(nil); err != nil {
		t.Fatal(err)
	}
	p.want("after it was turned off", later, wholeRecord)
}
