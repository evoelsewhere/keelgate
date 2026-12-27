package agents

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	inference "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// evalBoard is a tenant with an agent, its trial agent and a comparison over real SQL.
type evalBoard struct {
	t             *testing.T
	r             *PostgresRepository
	tenant        string
	agent, tryout AgentType
	c             EvalCase
}

func newEvalBoard(t *testing.T) *evalBoard {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM eval_trials WHERE tenant_id=$1`, `DELETE FROM eval_cases WHERE tenant_id=$1`, `DELETE FROM eval_gates WHERE tenant_id=$1`} {
			_, _ = r.pool.Exec(ctx, q, tenant)
		}
	})
	b := &evalBoard{t: t, r: r, tenant: tenant, agent: seedRunAgentType(t, r, tenant, IdentityModeAutonomous)}
	b.tryout = b.agent
	b.tryout.ID, b.tryout.Slug, b.tryout.TrialOf = uuid.NewString(), "trial-"+uuid.NewString()[:8], b.agent.ID
	if err := r.CreateAgentType(ctx, b.tryout); err != nil {
		t.Fatal(err)
	}
	b.c = EvalCase{ID: newEvalID("case"), TenantID: tenant, AgentTypeID: b.agent.ID, CreatedBy: "user-1",
		CaseBody: CaseBody{Name: "n", Message: "m", PrepareCommand: "p", CheckCommand: "c", Questions: []CaseQuestion{{Question: "q?", Expect: true}}}}
	if err := r.CreateEvalCase(ctx, b.c); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *evalBoard) trial() EvalTrial {
	return EvalTrial{ID: newEvalID("trial"), TenantID: b.tenant, AgentTypeID: b.agent.ID, BeforeKey: "old", AfterKey: "new", LimitUSD: 2.5, CreatedBy: "user-1",
		Before: AgentVersion{Instructions: "Old."}, After: AgentVersion{Instructions: "New.", Model: "m/two"}, Cases: []TrialCase{{ID: b.c.ID, Name: "n", Revision: 1}}}
}

func (b *evalBoard) begin() EvalTrial {
	b.t.Helper()
	t := b.trial()
	if err := b.r.CreateEvalTrial(context.Background(), t); err != nil {
		b.t.Fatal(err)
	}
	return t
}

func (b *evalBoard) result(t EvalTrial, side evalSide, key string) EvalResult {
	return EvalResult{ID: newEvalID("result"), TenantID: b.tenant, TrialID: t.ID, CaseID: b.c.ID, Revision: 1, VersionKey: key, Side: side, Round: roundBase, RunID: uuid.NewString()}
}

// The trial agent is in no list, and its parent's lists do not count its runs.
func TestPostgres_TrialAgentIsHidden(t *testing.T) {
	b, ctx := newEvalBoard(t), context.Background()
	got, err := b.r.GetTrialAgent(ctx, b.agent.ID)
	if err != nil || got.ID != b.tryout.ID || got.TrialOf != b.agent.ID {
		t.Fatalf("GetTrialAgent: %+v, %v", got, err)
	}
	for name, list := range map[string]func(context.Context, string) ([]AgentType, error){"ListAgentTypes": b.r.ListAgentTypes, "ListAgentTypesWithDeleted": b.r.ListAgentTypesWithDeleted} {
		ats, err := list(ctx, b.tenant)
		if err != nil || len(ats) != 1 || ats[0].ID != b.agent.ID {
			t.Errorf("%s lists %d agents, %v", name, len(ats), err)
		}
	}
	slugs, err := b.r.ListAllAgentTypeSlugs(ctx)
	if err != nil || slices.Contains(slugs, b.tryout.Slug) {
		t.Errorf("the slug of a trial agent is among those with scopes: %v", err)
	}
	again := b.tryout
	again.ID, again.Slug = uuid.NewString(), again.Slug+"x"
	if err = b.r.CreateAgentType(ctx, again); err == nil {
		t.Error("an agent has two trial agents")
	}
}

func TestPostgres_EvalCaseLife(t *testing.T) {
	b, ctx := newEvalBoard(t), context.Background()
	run := uuid.NewString()
	if _, _, err := b.r.CreateRun(ctx, Run{ID: run, TenantID: b.tenant, AgentTypeID: b.agent.ID}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false} {
		if begun, err := b.r.BeginSeal(ctx, b.c.ID, run, "key-1"); err != nil || begun != want {
			t.Fatalf("BeginSeal %d: %t, %v", i, begun, err)
		}
	}
	if key, err := b.r.SealKeyOf(ctx, run); err != nil || key != "key-1" {
		t.Fatalf("SealKeyOf: %q, %v", key, err)
	}
	if err := b.r.PutEvalCase(ctx, b.c, 1, false); !errors.Is(err, ErrEvalConflict) {
		t.Errorf("a case changed while it is prepared: %v", err)
	}
	if state, message, err := b.r.SealOutcome(ctx, run); err != nil || state != RunStatePending || message != "" {
		t.Errorf("outcome %s %q, %v", state, message, err)
	}
	if err := b.r.SealKept(ctx, run); err != nil {
		t.Fatal(err)
	}
	keys, err := b.r.AllSetupKeys(ctx)
	if err != nil || !slices.Contains(keys, "key-1") {
		t.Errorf("the sweep would remove the folder of a case: %v", err)
	}
	c, err := b.r.EvalCase(ctx, b.tenant, b.c.ID)
	if err != nil || c.Folder != SealReady || c.PreparedAt == nil || len(c.Questions) != 1 || !c.Questions[0].Expect {
		t.Fatalf("case %+v, %v", c, err)
	}
	if _, err = b.r.EvalCase(ctx, "another", b.c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another tenant reads the case: %v", err)
	}

	c.Name, c.Revision = "renamed", 2
	if err = b.r.PutEvalCase(ctx, *c, 7, false); !errors.Is(err, ErrEvalConflict) {
		t.Errorf("a change of a revision nobody read: %v", err)
	}
	if err = b.r.PutEvalCase(ctx, *c, 1, true); err != nil {
		t.Fatal(err)
	}
	if c, _ = b.r.EvalCase(ctx, b.tenant, b.c.ID); c.Folder != SealWaiting || c.Revision != 2 || c.Name != "renamed" {
		t.Errorf("after a change %+v", c)
	}
	trial := b.begin()
	if err = b.r.ArchiveEvalCase(ctx, b.tenant, b.c.ID); !errors.Is(err, ErrEvalConflict) {
		t.Errorf("a case left while a comparison uses it: %v", err)
	}
	trial.State = TrialStopped
	if _, err = b.r.EndEvalTrial(ctx, trial); err != nil {
		t.Fatal(err)
	}
	if err = b.r.ArchiveEvalCase(ctx, b.tenant, b.c.ID); err != nil {
		t.Fatal(err)
	}
	if keys, _ = b.r.AllSetupKeys(ctx); slices.Contains(keys, "key-1") {
		t.Error("the folder of a removed case is kept for ever")
	}
}

func TestPostgres_EvalTrialLife(t *testing.T) {
	b, ctx := newEvalBoard(t), context.Background()
	trial := b.begin()
	if err := b.r.CreateEvalTrial(ctx, EvalTrial{ID: "x", TenantID: b.tenant, AgentTypeID: b.agent.ID, Cases: []TrialCase{}, LimitUSD: 1}); !errors.Is(err, ErrEvalConflict) {
		t.Errorf("two comparisons of one agent: %v", err)
	}
	first, second := b.result(trial, sideBefore, "old"), b.result(trial, sideAfter, "new")
	if begun, err := b.r.BeginEvalResult(ctx, first); err != nil || !begun {
		t.Fatalf("BeginEvalResult: %t, %v", begun, err)
	}
	if begun, err := b.r.BeginEvalResult(ctx, second); err != nil || begun {
		t.Errorf("two runs of comparisons at once: %t, %v", begun, err)
	}
	if tried, err := b.r.TriedRun(ctx, first.RunID); err != nil || tried.Version.Instructions != "Old." {
		t.Errorf("the first run tries %+v, %v", tried, err)
	}
	for i, want := range []bool{true, false} {
		if claimed, err := b.r.ClaimEvalResult(ctx, first.ID); err != nil || claimed != want {
			t.Errorf("claim %d: %t, %v", i, claimed, err)
		}
	}
	first.State, first.Passed, first.CostUSD, first.Output, first.Answers = ResultDone, new(true), 0.25, "ok", []CaseAnswer{{Question: "q?", Verdict: "pass"}}
	if err := b.r.EndEvalResult(ctx, first); err != nil {
		t.Fatal(err)
	}
	if begun, err := b.r.BeginEvalResult(ctx, second); err != nil || !begun {
		t.Fatalf("the next run: %t, %v", begun, err)
	}
	if tried, err := b.r.TriedRun(ctx, second.RunID); err != nil || tried.Version.Model != "m/two" {
		t.Errorf("the second run tries %+v, %v", tried, err)
	}
	results, err := b.r.EvalResults(ctx, trial.ID)
	if err != nil || len(results) != 2 || results[0].ID != first.ID || !*results[0].Passed || results[0].Answers[0].Verdict != "pass" || results[1].Passed != nil {
		t.Fatalf("results %+v, %v", results, err)
	}
	read, err := b.r.EvalTrial(ctx, b.tenant, trial.ID)
	if err != nil || read.State != TrialRunning || read.SpentUSD != 0.25 || read.Runs != 2 || read.After.Model != "m/two" {
		t.Errorf("trial %+v, %v", read, err)
	}

	// Stopped with a run at work: the worker still sees it, and the next comparison reuses what was measured.
	trial.State, trial.StopReason = TrialStopped, "A person stopped it."
	if ended, err := b.r.EndEvalTrial(ctx, trial); err != nil || !ended {
		t.Fatalf("EndEvalTrial: %t, %v", ended, err)
	}
	seen := func() bool {
		open, err := b.r.OpenEvalTrials(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(open, func(x EvalTrial) bool { return x.ID == trial.ID })
	}
	if !seen() {
		t.Error("the run of a stopped comparison is forgotten")
	}
	second.State = ResultError
	if err = b.r.EndEvalResult(ctx, second); err != nil || seen() {
		t.Errorf("a settled comparison stays open: %v", err)
	}
	next := b.begin()
	for name, tc := range map[string]struct {
		revision int
		key      string
		except   string
		since    time.Time
		want     int
	}{
		"the same version":     {1, "old", next.ID, time.Now().Add(-time.Hour), 1},
		"another revision":     {2, "old", next.ID, time.Now().Add(-time.Hour), 0},
		"another version":      {1, "new", next.ID, time.Now().Add(-time.Hour), 0},
		"its own results":      {1, "old", trial.ID, time.Now().Add(-time.Hour), 0},
		"older than it may be": {1, "old", next.ID, time.Now().Add(time.Hour), 0},
	} {
		if got, err := b.r.EarlierResults(ctx, b.c.ID, tc.revision, tc.key, tc.except, tc.since); err != nil || len(got) != tc.want {
			t.Errorf("%s: %v, %v, want %d", name, got, err, tc.want)
		}
	}
	next.State, next.Verdict = TrialDone, TrialWorse
	if _, err = b.r.EndEvalTrial(ctx, next); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]TrialVerdict{"new": TrialWorse, "old": ""} {
		if got, err := b.r.VerdictOn(ctx, b.agent.ID, key); err != nil || got != want {
			t.Errorf("verdict on %s: %q, %v, want %q", key, got, err, want)
		}
	}
}

func TestPostgres_EvalGateAndWaits(t *testing.T) {
	b, ctx := newEvalBoard(t), context.Background()
	if gate, err := b.r.EvalGateOf(ctx, b.agent.ID); err != nil || gate != GateOff {
		t.Errorf("gate %s, %v", gate, err)
	}
	for _, g := range []EvalGate{GateWarn, GateHold} {
		if err := b.r.SetEvalGate(ctx, b.tenant, b.agent.ID, g, "user-1"); err != nil {
			t.Fatal(err)
		}
		if got, _ := b.r.EvalGateOf(ctx, b.agent.ID); got != g {
			t.Errorf("gate %s, want %s", got, g)
		}
	}
	queue := func(agentID string) {
		t.Helper()
		id := uuid.NewString()
		if _, _, err := b.r.CreateRun(ctx, Run{ID: id, TenantID: b.tenant, AgentTypeID: agentID}); err != nil {
			t.Fatal(err)
		}
		if err := b.r.QueueRun(ctx, id, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	before, err := b.r.WorkWaits(ctx)
	if err != nil || before {
		t.Skipf("other tests queued runs in this database: %t, %v", before, err)
	}
	queue(b.tryout.ID)
	if waits, _ := b.r.WorkWaits(ctx); waits {
		t.Error("a trial waits for itself")
	}
	queue(b.agent.ID)
	if waits, _ := b.r.WorkWaits(ctx); !waits {
		t.Error("a run of the agent at work does not hold trials back")
	}
	// A run that waits behind the other runs of its own agent holds nobody else up.
	if room, err := b.r.AgentHasRoom(ctx, b.agent.ID); err != nil || !room {
		t.Errorf("an agent without live runs has room: %t, %v", room, err)
	}
	if _, err := b.r.pool.Exec(ctx, `UPDATE agent_types SET max_concurrent_runs = 1 WHERE id = $1`, b.agent.ID); err != nil {
		t.Fatal(err)
	}
	live := uuid.NewString()
	if _, _, err := b.r.CreateRun(ctx, Run{ID: live, TenantID: b.tenant, AgentTypeID: b.agent.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.r.pool.Exec(ctx, `UPDATE runs SET state = 'idle' WHERE id = $1`, live); err != nil {
		t.Fatal(err)
	}
	if room, err := b.r.AgentHasRoom(ctx, b.agent.ID); err != nil || room {
		t.Errorf("a full agent has room: %t, %v", room, err)
	}
	if waits, err := b.r.WorkWaits(ctx); err != nil || waits {
		t.Errorf("a run behind its own agent's runs holds everybody up: %t, %v", waits, err)
	}
}

// Why a person saved a version past the gate stands in the event of the update, and nowhere else.
func TestPostgres_UntriedReasonInEvent(t *testing.T) {
	b, ctx := newEvalBoard(t), context.Background()
	at, err := b.r.GetAgentType(ctx, b.agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"An urgent fix.", ""} {
		at.SystemPrompt, at.untriedReason = "Version "+want, want
		if err = b.r.UpdateAgentType(ctx, *at); err != nil {
			t.Fatal(err)
		}
		var got *string
		if err = b.r.pool.QueryRow(ctx, `
			SELECT envelope #>> '{data,entity,untried_reason}' FROM event_outbox
			WHERE tenant_id = $1 AND type = 'agents.agent.updated.v1' ORDER BY position DESC LIMIT 1`, b.tenant).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if storage.Deref(got) != want {
			t.Errorf("the event says %q, want %q", storage.Deref(got), want)
		}
	}
}

// An agent that is deleted takes its evals along, and its hidden agent keeps no environment from being deleted.
func TestPostgres_EndEvals(t *testing.T) {
	b, ctx := newEvalBoard(t), context.Background()
	env := testEnvironment(t, b.r, b.tenant, "go")
	tryout, err := b.r.GetAgentType(ctx, b.tryout.ID)
	if err != nil {
		t.Fatal(err)
	}
	tryout.Environments = []AgentEnvironment{{EnvironmentID: env.ID, IsDefault: true}}
	if err = b.r.UpdateAgentType(ctx, *tryout); err != nil {
		t.Fatal(err)
	}
	if got, err := b.r.ListAgentTypesByEnvironment(ctx, b.tenant, env.ID); err != nil || len(got) != 0 {
		t.Errorf("the environment names its hidden agents: %d, %v", len(got), err)
	}
	trial := b.begin()
	if err = b.r.DeleteEnvironment(ctx, b.tenant, env.ID); !errors.Is(err, ErrEnvironmentInUse) {
		t.Errorf("an environment left while a comparison works in it: %v", err)
	}
	if err = b.r.EndEvalsOf(ctx, b.agent.ID); err != nil {
		t.Fatal(err)
	}
	if err = b.r.DeleteEnvironment(ctx, b.tenant, env.ID); err != nil {
		t.Errorf("a hidden agent holds an environment: %v", err)
	}
	if got, err := b.r.EvalTrial(ctx, b.tenant, trial.ID); err != nil || got.State != TrialStopped || got.EndedAt == nil {
		t.Errorf("the comparison is %+v, %v", got, err)
	}
	if got, err := b.r.EvalCases(ctx, b.tenant, b.agent.ID); err != nil || len(got) != 0 {
		t.Errorf("%d cases are left, %v", len(got), err)
	}
}

func TestPostgres_WorksSince(t *testing.T) {
	b, ctx := newEvalBoard(t), context.Background()
	run := uuid.NewString()
	if _, _, err := b.r.CreateRun(ctx, Run{ID: run, TenantID: b.tenant, AgentTypeID: b.tryout.ID}); err != nil {
		t.Fatal(err)
	}
	if err := b.r.PutRunCheck(ctx, run, storedCheck{RunCheck: RunCheck{Command: "true", TimeoutSeconds: 5}, State: checkWaiting, Purpose: checkTrial}); err != nil {
		t.Fatal(err)
	}
	if since, err := b.r.WorksSince(ctx, run); err != nil || since != nil {
		t.Errorf("a trial that waits for its sandbox works since %v, %v", since, err)
	}
	if _, err := b.r.BeginRunCheck(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err := b.r.EndRunCheck(ctx, run, checkWork, "m"); err != nil {
		t.Fatal(err)
	}
	if since, err := b.r.WorksSince(ctx, run); err != nil || since == nil || time.Since(*since) > time.Minute {
		t.Errorf("works since %v, %v", since, err)
	}
}

// boardRuns ends each run of a comparison as it is told, over the real store.
type boardRuns struct {
	*PostgresRepository
	state   RunState
	cost    float64
	ceiling *inference.RunBudget
	began   int
	asker   caseAsker
}

func (h *boardRuns) UnpreparedCases(context.Context) ([]EvalCase, error) { return nil, nil }
func (h *boardRuns) WorkWaits(context.Context) (bool, error)             { return false, nil }
func (h *boardRuns) startEvalRun(context.Context, evalRun) error         { h.began++; return nil }
func (h *boardRuns) checkTrialRun(context.Context, string, string) (caseCheck, error) {
	return caseCheck{passed: true}, nil
}
func (h *boardRuns) endTrialRun(context.Context, Run)           {}
func (h *boardRuns) stopTrialRun(context.Context, string) error { return nil }
func (h *boardRuns) readTrialRun(_ context.Context, id string) (*Run, float64, string, error) {
	return &Run{ID: id, State: h.state}, h.cost, "", nil
}
func (h *boardRuns) budgetStop(context.Context, string) (*inference.RunBudget, bool, error) {
	return h.ceiling, true, nil
}

// play moves a comparison on until it ends.
func (b *evalBoard) play(h *boardRuns, t EvalTrial) *EvalTrial {
	b.t.Helper()
	ctx := context.Background()
	types, _ := newModeTestService(b.t)
	w := &EvalWorker{store: h, runs: h, agents: h, asker: h.asker, logger: types.logger, now: time.Now}
	for range 40 {
		got, err := b.r.EvalTrial(ctx, b.tenant, t.ID)
		if err != nil {
			b.t.Fatal(err)
		}
		if !got.open() {
			return got
		}
		if err = w.advance(ctx, *got, false); err != nil {
			b.t.Fatal(err)
		}
	}
	b.t.Fatal("the comparison does not end")
	return nil
}

func (b *evalBoard) prepared() {
	b.t.Helper()
	if _, err := b.r.pool.Exec(context.Background(), `UPDATE eval_cases SET seal_state = 'ready', seal_key = 'k' WHERE id = $1`, b.c.ID); err != nil {
		b.t.Fatal(err)
	}
}

// A run that a budget outside of the agent cut leaves nothing behind for the next comparison.
func TestPostgres_ACutRunIsNotUsedAgain(t *testing.T) {
	for name, tc := range map[string]struct {
		ceiling inference.RunBudget
		reason  string
	}{
		"the limit of the comparison": {inference.RunBudget{Window: "run", LimitUSD: 2.5}, "It reached its limit of 2.50 USD."},
		"the budget of the tenant":    {inference.RunBudget{Window: "monthly", LimitUSD: 100}, "A budget outside of the comparison is used up, so no run can go on."},
	} {
		t.Run(name, func(t *testing.T) {
			b := newEvalBoard(t)
			b.prepared()
			h := &boardRuns{PostgresRepository: b.r, state: RunStateBudgetExhausted, ceiling: &tc.ceiling}
			if got := b.play(h, b.begin()); got.State != TrialStopped || got.StopReason != tc.reason || h.began != 1 {
				t.Errorf("the first comparison: %s %q after %d runs", got.State, got.StopReason, h.began)
			}
			h.state, h.cost, h.began = RunStateIdle, 0.02, 0
			if got := b.play(h, b.begin()); got.Verdict != TrialNoDifference || h.began != 4 {
				t.Errorf("the second comparison: %q after %d runs, want %q after 4", got.Verdict, h.began, TrialNoDifference)
			}
		})
	}
}

// Both versions get the notes as they were when the comparison began, and results made with other notes are not used again.
func TestPostgres_TrialMemories(t *testing.T) {
	b, ctx := newEvalBoard(t), context.Background()
	b.prepared()
	notes := &memoryBoard{t: t, r: b.r, tenant: b.tenant, agent: b.agent}
	t.Cleanup(func() { _, _ = b.r.pool.Exec(ctx, `DELETE FROM memories WHERE tenant_id=$1`, b.tenant) })
	m := notes.add(notes.memory(MemoryOwner{AgentTypeID: b.agent.ID}, MemoryActive, "Use --old.", ""))
	f, _, _, _ := newTestService(t)
	f.run.SetMemories(b.r)
	begin := func() EvalTrial {
		t.Helper()
		memories, err := f.run.memoriesToTry(ctx, b.agent)
		if err != nil {
			t.Fatal(err)
		}
		trial := b.trial()
		trial.Memories = memories
		if err = b.r.CreateEvalTrial(ctx, trial); err != nil {
			t.Fatal(err)
		}
		return trial
	}
	first := begin()
	edit := func(version int, change MemoryChange) {
		t.Helper()
		if _, err := b.r.ChangeMemory(ctx, b.tenant, m.ID, version, "user-1", func(m *Memory) error { return change.apply(m, time.Now()) }); err != nil {
			t.Fatal(err)
		}
	}
	h := &boardRuns{PostgresRepository: b.r, state: RunStateIdle}
	if got := b.play(h, first); got.Verdict != TrialNoDifference || h.began != 4 || len(got.Memories) != 1 {
		t.Fatalf("the first comparison: %+v after %d runs", got, h.began)
	}
	// To vouch for a note changes nothing that a run sees.
	edit(1, MemoryChange{ExpiresInDays: 30})
	h.began = 0
	if b.play(h, begin()); h.began != 1 {
		t.Errorf("with the same notes %d runs were needed, want the one of the new version", h.began)
	}
	edit(1, MemoryChange{Text: new("Use --new.")})
	h.began = 0
	if b.play(h, begin()); h.began != 4 {
		t.Errorf("with other notes %d runs were needed, want all 4", h.began)
	}
	results, err := b.r.EvalResults(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	given, err := b.r.TrialMemories(ctx, results[0].RunID)
	if err != nil || len(given) != 1 || given[0].Text != "Use --old." || given[0].Given != givenAtStart || !given[0].ChangedSince {
		t.Errorf("a run of the first comparison got %+v, %v", given, err)
	}
}

// uselessAsker is a model that charges for answers nobody can read.
type uselessAsker struct{}

func (uselessAsker) AskAbout(context.Context, string, string, string, []CaseQuestion) ([]CaseAnswer, float64, error) {
	return nil, 0.75, errChatAnswer
}

// What the questions cost counts towards the limit of the comparison and the month of the factory, answered or not.
func TestPostgres_CostOfQuestionsWithoutAnAnswer(t *testing.T) {
	b, ctx := newEvalBoard(t), context.Background()
	b.prepared()
	factory := uuid.NewString()
	if _, err := b.r.pool.Exec(ctx, `UPDATE agent_types SET factory_id = $2 WHERE id = $1`, b.agent.ID, factory); err != nil {
		t.Fatal(err)
	}
	trial := b.trial()
	trial.GraderModel, trial.LimitUSD = "m/a", 1.5
	if err := b.r.CreateEvalTrial(ctx, trial); err != nil {
		t.Fatal(err)
	}
	h := &boardRuns{PostgresRepository: b.r, state: RunStateIdle, asker: uselessAsker{}}
	got := b.play(h, trial)
	if got.State != TrialStopped || got.SpentUSD != 1.5 || h.began != 2 {
		t.Errorf("%s after %d runs, spent %v", got.State, h.began, got.SpentUSD)
	}
	if usd, err := NewRepositoryImportStore(b.r.pool).FactoryMonthCost(ctx, b.tenant, factory); err != nil || usd != 1.5 {
		t.Errorf("the factory paid %v this month, %v, want 1.5", usd, err)
	}
}

// An edit of the name or the questions keeps the revision, since earlier results still count. A second person who saw the
// case before is told of it all the same.
func TestPostgres_TwoPeopleEditACase(t *testing.T) {
	b := newEvalBoard(t)
	b.prepared()
	types, repo := newModeTestService(t, "agents:write", "agents:read")
	at := b.agent
	repo.agentTypes[at.ID] = &at
	svc := NewEvalService(b.r, types, nil, types.authz, types.logger)
	ctx := withPrincipalCtx(t.Context(), b.tenant, token.PrincipalTypeHuman, "user-1")
	seen, err := b.r.EvalCase(ctx, b.tenant, b.c.ID)
	if err != nil {
		t.Fatal(err)
	}
	save := func(edit func(*CaseBody), read time.Time) (*EvalCase, error) {
		body := seen.CaseBody
		edit(&body)
		return svc.ChangeCase(ctx, seen.ID, CaseChange{CaseBody: body, Revision: seen.Revision, UpdatedAt: &read})
	}
	first, err := save(func(c *CaseBody) { c.Questions = []CaseQuestion{{Question: "Did it name the caller?", Expect: true}} }, seen.UpdatedAt)
	if err != nil || first.Revision != seen.Revision || first.UpdatedAt.Equal(seen.UpdatedAt) {
		t.Fatalf("the first save: %+v, %v", first, err)
	}
	if _, err = save(func(c *CaseBody) { c.Name = "Renamed" }, seen.UpdatedAt); !errors.Is(err, ErrEvalConflict) {
		t.Errorf("the second save threw the first away: %v", err)
	}
	// The one who reads it again may save.
	if _, err = save(func(c *CaseBody) { c.Name = "Renamed" }, first.UpdatedAt); err != nil {
		t.Error(err)
	}
	// What was read a moment ago in the service is held to the same.
	stale := *seen
	if err = b.r.PutEvalCase(ctx, stale, stale.Revision, true); !errors.Is(err, ErrEvalConflict) {
		t.Errorf("a preparation of a case that changed meanwhile: %v", err)
	}
}
