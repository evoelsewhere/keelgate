package agents

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	inference "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// The folder of a case has one commit: the history of a checkout may hold the answer.
func TestSealAndTrialCommands(t *testing.T) {
	for _, tool := range []string{"bash", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	home, workspace := t.TempDir(), t.TempDir()
	run := func(command string) (string, error) {
		cmd := exec.CommandContext(t.Context(), "bash", "-c", command)
		cmd.Env = []string{"HOME=" + home, "WORKSPACE=" + workspace, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	prepare := `git init -q shop && cd shop
git config user.name a && git config user.email a@example.invalid
echo bug > main.go && git add . && git commit -qm "The bug"
echo fixed > main.go && git commit -qam "The fix that a trial must not see"
git remote add origin https://user:secret@example.invalid/shop.git
git checkout -q HEAD~1
echo "a b" > "a file"
echo done
exit 0`
	if out, err := run(sealCommand(prepare)); err != nil {
		t.Fatalf("seal: %v\n%s", err, out)
	}
	if out, err := run(trialCommand); err != nil {
		t.Fatalf("trial: %v\n%s", err, out)
	}
	out, err := run(`cd "$WORKSPACE/shop" && git log --all --format=%s && git reflog | wc -l && git remote -v && git status --porcelain && cat main.go && ls -a "$WORKSPACE"`)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := strings.Fields(out); !slices.Equal(got, []string{"The", "state", "of", "the", "case", "1", "bug", ".", "..", "outbox", "shop"}) {
		t.Errorf("the workspace shows:\n%s", out)
	}
	if left, _ := exec.CommandContext(t.Context(), "grep", "-r", "-l", "-e", "must not see", "-e", "secret", home, workspace).Output(); len(left) != 0 {
		t.Errorf("the answer or the credential stays in %s", left)
	}
	if _, err = os.Stat(filepath.Join(workspace, "shop", "a file")); err != nil {
		t.Error(err)
	}

	if out, err = run(sealCommand("exit 3")); err == nil {
		t.Errorf("a preparation that failed was kept: %s", out)
	}
}

func TestCaseBody_Clean(t *testing.T) {
	good := CaseBody{Name: "Tests pass", Message: "Fix it.", CheckCommand: "make test"}
	for name, tc := range map[string]struct {
		edit func(*CaseBody)
		want string
	}{
		"good":              {func(*CaseBody) {}, ""},
		"nothing to check":  {func(b *CaseBody) { b.CheckCommand = " " }, "check_command is empty"},
		"no message":        {func(b *CaseBody) { b.Message = "" }, "message"},
		"six questions":     {func(b *CaseBody) { b.Questions = make([]CaseQuestion, 6) }, "at most 5"},
		"an empty question": {func(b *CaseBody) { b.Questions = make([]CaseQuestion, 1) }, "a question"},
		"a token": {func(b *CaseBody) {
			b.PrepareCommand = "git clone https://ghp_" + strings.Repeat("a", 36) + "@github.com/a/b"
		}, "looks like a key"},
	} {
		b := good
		tc.edit(&b)
		_, err := b.clean()
		if tc.want == "" && err != nil || tc.want != "" && (!errors.Is(err, ErrInvalidEval) || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

// A trial holds the right to call its models and nothing of its environment's.
func TestTrialAgent_ReachesNothing(t *testing.T) {
	env := Environment{ID: "env-1", TenantID: "t-1", Slug: "dev", EgressHosts: []string{"registry.example.com"},
		Connectors: []Connector{{Connection: "github", Actions: []string{"contents:write"}}}}
	resolver := NewScopeResolver(environmentOverlay{env: env}, nil)
	at := AgentType{ID: "trial", TenantID: "t-1", GrantScopes: deriveInferenceScopes("m/one"), Environments: []AgentEnvironment{{EnvironmentID: "env-1", IsDefault: true}}}
	reaches := func(at AgentType) string {
		scopes, err := resolver.EffectiveScopes(t.Context(), at)
		if err != nil {
			t.Fatal(err)
		}
		access, err := resolver.EffectiveAccess(t.Context(), at)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(scopes, access.Hosts, access.Connectors)
	}
	if got := reaches(at); !strings.Contains(got, "registry.example.com") || !strings.Contains(got, "contents:write") {
		t.Fatalf("the environment gives its agent nothing: %s", got)
	}
	at.TrialOf = "at-1"
	if got, want := reaches(at), "[inference:invoke inference:m:one:use] [] []"; got != want {
		t.Errorf("a trial reaches %s, want %s", got, want)
	}
}

func TestTrialAgent_RunsOnlyInComparisons(t *testing.T) {
	f, repo, _, _ := newTestService(t)
	parent := seedModeAgentType(t, repo, IdentityModeAutonomous)
	trial := AgentType{ID: "trial-1", TenantID: "t-1", Slug: "trial-x", TrialOf: parent.ID, State: AgentTypeStateActive, IdentityMode: IdentityModeAutonomous}
	if err := repo.CreateAgentType(context.Background(), trial); err != nil {
		t.Fatal(err)
	}
	ctx := withPrincipalCtx(t.Context(), "t-1", token.PrincipalTypeHuman, "user-1")
	if _, err := f.run.StartRun(ctx, StartRunRequest{AgentTypeID: "trial-1", InitialMessage: "hi"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a person started a trial agent: %v", err)
	}
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "trial-1", State: RunStateIdle, CreatedBy: "user-1"})
	if err := f.run.SendMessage(ctx, "run-1", SendMessageRequest{Content: "a hint"}); !errors.Is(err, ErrRunNotAcceptingMessages) {
		t.Errorf("a person helped a trial: %v", err)
	}
}

// evalBench is a store in memory with an agent whose versions pass each case with a chance of their own.
type evalBench struct {
	evalStore
	t       *testing.T
	chance  func() float64 // of the next run
	cases   []EvalCase
	trial   EvalTrial
	results []EvalResult
	pass    map[evalSide]map[string]float64
	// ends says how the next runs end in place of a check, oldest first.
	ends    []RunState
	cost    float64
	waits   bool
	full    string // an agent with no place free
	seal    RunState
	gone    bool // no run exists
	started int
	stopped int
	sealed  int
	// refused is what the limit of the factory says from the second run on.
	refused error
	// ceiling is the budget that ended a run whose end is budget_exhausted.
	ceiling *inference.RunBudget
	// late is true while the event that names it is not written, and ended when such a run ended.
	late  bool
	ended *time.Time
}

func newEvalBench(t *testing.T, names ...string) *evalBench {
	b := &evalBench{t: t, chance: rand.New(rand.NewPCG(7, 7)).Float64, pass: map[evalSide]map[string]float64{sideBefore: {}, sideAfter: {}}, cost: 0.5}
	b.trial = EvalTrial{ID: "trial-1", TenantID: "t-1", AgentTypeID: "at-1", BeforeKey: "old", AfterKey: "new", State: TrialQueued, LimitUSD: 1000}
	for _, n := range names {
		b.cases = append(b.cases, EvalCase{ID: n, Revision: 1, Folder: SealReady, CaseBody: CaseBody{Name: n, Message: "Do " + n, CheckCommand: "true"}})
		b.trial.Cases = append(b.trial.Cases, TrialCase{ID: n, Name: n, Revision: 1})
		b.pass[sideBefore][n], b.pass[sideAfter][n] = 1, 1
	}
	return b
}

func (b *evalBench) UnpreparedCases(context.Context) ([]EvalCase, error) {
	return slices.DeleteFunc(slices.Clone(b.cases), func(c EvalCase) bool { return c.Folder != SealWaiting && c.Folder != SealRunning }), nil
}
func (b *evalBench) BeginSeal(_ context.Context, id, runID, _ string) (bool, error) {
	i := slices.IndexFunc(b.cases, func(c EvalCase) bool { return c.ID == id })
	b.cases[i].Folder, b.cases[i].FolderRunID = SealRunning, runID
	return true, nil
}
func (b *evalBench) SealOutcome(context.Context, string) (RunState, string, error) {
	return cmp.Or(b.seal, RunStateActive), "", nil
}
func (b *evalBench) OpenEvalTrials(context.Context) ([]EvalTrial, error) {
	if !b.trial.open() && !slices.ContainsFunc(b.results, func(r EvalResult) bool { return r.State == ResultRunning }) {
		return nil, nil
	}
	return []EvalTrial{b.trial}, nil
}
func (b *evalBench) EvalCases(context.Context, string, string) ([]EvalCase, error) {
	return b.cases, nil
}
func (b *evalBench) EvalResults(context.Context, string) ([]EvalResult, error) {
	return slices.Clone(b.results), nil
}
func (b *evalBench) EarlierResults(context.Context, string, int, string, string, time.Time) ([]bool, error) {
	return nil, nil
}
func (b *evalBench) WorkWaits(context.Context) (bool, error) { return b.waits, nil }
func (b *evalBench) AgentHasRoom(_ context.Context, id string) (bool, error) {
	return id == "" || id != b.full, nil
}
func (b *evalBench) BeginEvalResult(_ context.Context, e EvalResult) (bool, error) {
	if slices.ContainsFunc(b.results, func(r EvalResult) bool { return r.State == ResultRunning || r.State == ResultChecking }) {
		b.t.Error("two trials at once")
	}
	e.State = ResultRunning
	b.results = append(b.results, e)
	return true, nil
}
func (b *evalBench) ClaimEvalResult(context.Context, string) (bool, error) { return true, nil }
func (b *evalBench) EndEvalResult(_ context.Context, e EvalResult) error {
	i := slices.IndexFunc(b.results, func(r EvalResult) bool { return r.ID == e.ID })
	b.results[i] = e
	return nil
}
func (b *evalBench) EndEvalTrial(_ context.Context, t EvalTrial) (bool, error) {
	b.trial = t
	return true, nil
}
func (b *evalBench) GetAgentType(context.Context, string) (*AgentType, error) {
	return &AgentType{ID: "at-1"}, nil
}
func (b *evalBench) GetTrialAgent(context.Context, string) (*AgentType, error) {
	return &AgentType{ID: "trial", TrialOf: "at-1"}, nil
}

func (b *evalBench) startEvalRun(_ context.Context, e evalRun) error {
	if b.refused != nil && b.started > 0 {
		return b.refused
	}
	if e.purpose == checkSeal {
		b.sealed++
		return nil
	}
	if e.purpose != checkTrial || e.command != trialCommand {
		b.t.Errorf("started %+v", e)
	}
	b.started++
	return nil
}
func (b *evalBench) readTrialRun(_ context.Context, id string) (*Run, float64, string, error) {
	if b.gone {
		return nil, 0, "", ErrNotFound
	}
	state := RunStateIdle
	if len(b.ends) > 0 {
		state, b.ends = b.ends[0], b.ends[1:]
	}
	return &Run{ID: id, State: state, CompletedAt: b.ended}, b.cost, "", nil
}
func (b *evalBench) budgetStop(context.Context, string) (*inference.RunBudget, bool, error) {
	return b.ceiling, !b.late, nil
}
func (b *evalBench) checkTrialRun(_ context.Context, runID, _ string) (caseCheck, error) {
	r := b.results[slices.IndexFunc(b.results, func(r EvalResult) bool { return r.RunID == runID })]
	return caseCheck{passed: b.chance() < b.pass[r.Side][r.CaseID]}, nil
}
func (b *evalBench) endTrialRun(context.Context, Run) {}
func (b *evalBench) stopTrialRun(context.Context, string) error {
	if b.gone {
		return ErrNotFound
	}
	b.stopped++
	return nil
}
func (b *evalBench) FailSeal(_ context.Context, id, message string) error {
	c := &b.cases[slices.IndexFunc(b.cases, func(c EvalCase) bool { return c.ID == id })]
	c.Folder, c.FolderError = SealFailed, message
	return nil
}

func (b *evalBench) play() {
	types, _ := newModeTestService(b.t)
	w := &EvalWorker{store: b, runs: b, agents: b, logger: types.logger, now: time.Now}
	for range 500 {
		if !b.trial.open() {
			return
		}
		w.Step(b.t.Context())
	}
	b.t.Fatal("the comparison does not end")
}

func TestEvalWorker(t *testing.T) {
	for name, tc := range map[string]struct {
		edit    func(*evalBench)
		state   TrialState
		verdict TrialVerdict
		cases   map[string]CaseVerdict
		runs    int
	}{
		"nothing changed":          {func(*evalBench) {}, TrialDone, TrialNoDifference, map[string]CaseVerdict{"a": CaseSame, "b": CaseSame}, 8},
		"one case broke":           {func(b *evalBench) { b.pass[sideAfter]["b"] = 0 }, TrialDone, TrialWorse, map[string]CaseVerdict{"a": CaseSame, "b": CaseWorse}, 4 + 3 + 2 + 4},
		"a case that never passed": {func(b *evalBench) { b.pass[sideBefore]["b"] = 0 }, TrialDone, TrialNoDifference, map[string]CaseVerdict{"a": CaseSame, "b": CaseUnstable}, 4 + 1},
		"one run was lost":         {func(b *evalBench) { b.ends = []RunState{RunStateFailed} }, TrialDone, TrialNoDifference, map[string]CaseVerdict{"a": CaseSame, "b": CaseSame}, 9},
		"every run is lost":        {func(b *evalBench) { b.ends = slices.Repeat([]RunState{RunStateFailed}, 9) }, TrialDone, TrialUnsure, map[string]CaseVerdict{"a": CaseBroken, "b": CaseBroken}, 6},
		"a run ran out of the budget of the agent": {func(b *evalBench) {
			b.ends, b.ceiling = []RunState{RunStateBudgetExhausted}, &inference.RunBudget{Scope: "run", Window: "run", LimitUSD: 5}
		}, TrialDone, TrialNoDifference, map[string]CaseVerdict{"a": CaseUnstable, "b": CaseSame}, 5},
		"a budget nobody could read": {func(b *evalBench) { b.ends = []RunState{RunStateBudgetExhausted} }, TrialDone, TrialNoDifference, map[string]CaseVerdict{"a": CaseSame, "b": CaseSame}, 9},
		"the limit is reached":       {func(b *evalBench) { b.trial.LimitUSD = 1 }, TrialStopped, "", nil, 2},
		"a case changed meanwhile":   {func(b *evalBench) { b.cases[1].Revision = 2 }, TrialDone, TrialUnsure, map[string]CaseVerdict{"a": CaseSame, "b": CaseBroken}, 4},
	} {
		t.Run(name, func(t *testing.T) {
			b := newEvalBench(t, "a", "b")
			tc.edit(b)
			b.play()
			if b.trial.State != tc.state || b.trial.Verdict != tc.verdict || b.started != tc.runs {
				t.Errorf("%s %q after %d runs, want %s %q after %d", b.trial.State, b.trial.Verdict, b.started, tc.state, tc.verdict, tc.runs)
			}
			for id, want := range tc.cases {
				if got := b.trial.Verdicts[id]; got != want {
					t.Errorf("case %s is %s, want %s", id, got, want)
				}
			}
		})
	}
}

// A run that a budget stopped says something about its version only when it was the agent's own limit for a run.
func TestEvalWorker_BudgetStops(t *testing.T) {
	ceiling := func(window string, limit float64) *inference.RunBudget {
		return &inference.RunBudget{Window: window, LimitUSD: limit}
	}
	for name, tc := range map[string]struct {
		ceiling *inference.RunBudget
		state   ResultState
		reason  string // why the comparison stops, "" when it goes on
	}{
		"the agent's own":     {ceiling("run", 0.5), ResultDone, ""},
		"the comparison's":    {ceiling("run", 2.00004), ResultError, "It reached its limit of 2.00 USD."},
		"the tenant's":        {ceiling("monthly", 0.5), ResultError, "A budget outside of the comparison is used up, so no run can go on."},
		"one that is unknown": {nil, ResultError, ""},
	} {
		t.Run(name, func(t *testing.T) {
			b := newEvalBench(t, "a")
			b.trial.LimitUSD, b.ceiling, b.cost, b.ends = 2, tc.ceiling, 0.1, []RunState{RunStateBudgetExhausted}
			b.play()
			first := b.results[0]
			if first.State != tc.state || (first.Passed != nil) != (tc.state == ResultDone) {
				t.Errorf("the result is %+v", first)
			}
			if b.trial.StopReason != tc.reason || (b.trial.State == TrialStopped) != (tc.reason != "") || tc.reason != "" && b.started != 1 {
				t.Errorf("%s %q after %d runs", b.trial.State, b.trial.StopReason, b.started)
			}
		})
	}
}

// The state of a run is there a moment before the event that names the budget. The result waits for it, and not for ever.
func TestEvalWorker_WaitsForTheBudget(t *testing.T) {
	now := time.Now()
	for name, tc := range map[string]struct {
		ended time.Time
		want  ResultState
	}{"just ended": {now.Add(-time.Second), ResultRunning}, "ended long ago": {now.Add(-time.Hour), ResultError}} {
		b := newEvalBench(t, "a")
		b.trial.State, b.late, b.ended, b.ends = TrialRunning, true, &tc.ended, []RunState{RunStateBudgetExhausted}
		b.results = []EvalResult{{ID: "r", CaseID: "a", Revision: 1, RunID: "run-1", Side: sideBefore, Round: roundBase, State: ResultRunning, StartedAt: now.Add(-2 * time.Hour)}}
		types, _ := newModeTestService(t)
		w := &EvalWorker{store: b, runs: b, agents: b, logger: types.logger, now: func() time.Time { return now }}
		if err := w.advance(t.Context(), b.trial, true); err != nil {
			t.Fatal(err)
		}
		if got := b.results[0].State; got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

// The ceiling stands in an event that is written just after the state of the run.
func TestRunService_BudgetStop(t *testing.T) {
	f, repo, _, _ := newTestService(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateBudgetExhausted})
	if ceiling, recorded, err := f.run.budgetStop(t.Context(), "run-1"); err != nil || recorded || ceiling != nil {
		t.Errorf("before the event: %+v %t, %v", ceiling, recorded, err)
	}
	want := inference.RunBudget{Scope: "run", Window: "run", LimitUSD: 2}
	if err := recordRunState(t.Context(), repo, nil, "run-1", RunStateBudgetExhausted, &want); err != nil {
		t.Fatal(err)
	}
	if ceiling, recorded, err := f.run.budgetStop(t.Context(), "run-1"); err != nil || !recorded || ceiling == nil || *ceiling != want {
		t.Errorf("after it: %+v %t, %v", ceiling, recorded, err)
	}
}

// A factory at its limit ends a comparison with the reason, and does not try the runs that are left.
func TestEvalWorker_FactoryAtItsLimit(t *testing.T) {
	const why = "Not started: the runs of this factory have reached its limit of $50.00 for this month. Who manages the factory can raise it."
	b := newEvalBench(t, "a", "b")
	b.refused = &FactoryBudgetError{LimitUSD: 50}
	b.play()
	last := b.results[len(b.results)-1]
	if b.trial.State != TrialStopped || b.trial.StopReason != why || b.started != 1 || len(b.results) != 2 || last.State != ResultError || last.Output != why {
		t.Errorf("%s %q after %d runs and %d results, the last %+v", b.trial.State, b.trial.StopReason, b.started, len(b.results), last)
	}
	b.cases[0].Folder = SealWaiting
	types, _ := newModeTestService(t)
	(&EvalWorker{store: b, runs: b, agents: b, logger: types.logger, now: time.Now}).Step(t.Context())
	if b.cases[0].Folder != SealFailed || b.cases[0].FolderError != why {
		t.Errorf("the folder is %s, %q", b.cases[0].Folder, b.cases[0].FolderError)
	}
}

// Work comes first: no trial starts while a run waits.
func TestEvalWorker_GivesWay(t *testing.T) {
	b := newEvalBench(t, "a")
	b.waits = true
	types, _ := newModeTestService(t)
	w := &EvalWorker{store: b, runs: b, agents: b, logger: types.logger, now: time.Now}
	w.Step(t.Context())
	if b.started != 0 {
		t.Fatal("a trial started while work waits")
	}
	b.waits = false
	w.Step(t.Context())
	if b.started != 1 {
		t.Fatal("no trial started once nothing waits")
	}
	// A comparison that a person stopped gives up its run.
	b.trial.State = TrialStopped
	w.Step(t.Context())
	if b.stopped != 1 || b.results[0].State != ResultError {
		t.Errorf("stopped %d runs, the result is %s", b.stopped, b.results[0].State)
	}
}

// A small host has room for one sandbox more, so folders are made one after the other and before any trial.
func TestEvalWorker_PreparesOneCaseAtATime(t *testing.T) {
	b := newEvalBench(t, "a", "b", "c")
	for i := range b.cases {
		b.cases[i].Folder = SealWaiting
	}
	b.trial.State = TrialDone
	types, _ := newModeTestService(t)
	w := &EvalWorker{store: b, runs: b, agents: b, logger: types.logger, now: time.Now}
	for i, want := range []int{1, 1, 2} {
		w.Step(t.Context())
		if b.sealed != want {
			t.Fatalf("after step %d %d folders were begun, want %d", i+1, b.sealed, want)
		}
		if i == 1 {
			b.cases[0].Folder = SealReady
		}
	}
	b.waits = true
	b.cases[1].Folder = SealReady
	if w.Step(t.Context()); b.sealed != 2 {
		t.Error("a folder was begun while work waits")
	}
}

type fixedGate struct {
	gateStore
	gate    EvalGate
	verdict TrialVerdict
}

func (g fixedGate) EvalGateOf(context.Context, string) (EvalGate, error) { return g.gate, nil }
func (g fixedGate) VerdictOn(context.Context, string, string) (TrialVerdict, error) {
	return g.verdict, nil
}

func TestUpdateAgentType_Gate(t *testing.T) {
	for name, tc := range map[string]struct {
		gate   fixedGate
		req    UpdateAgentTypeRequest
		person bool
		held   bool
		want   error
	}{
		"off":                      {fixedGate{gate: GateOff}, UpdateAgentTypeRequest{SystemPrompt: new("New.")}, true, false, nil},
		"warn":                     {fixedGate{gate: GateWarn}, UpdateAgentTypeRequest{SystemPrompt: new("New.")}, true, false, nil},
		"hold, untried":            {fixedGate{gate: GateHold}, UpdateAgentTypeRequest{SystemPrompt: new("New.")}, true, true, nil},
		"hold, worse":              {fixedGate{gate: GateHold, verdict: TrialWorse}, UpdateAgentTypeRequest{SystemPrompt: new("New.")}, true, true, nil},
		"hold, not sure":           {fixedGate{gate: GateHold, verdict: TrialUnsure}, UpdateAgentTypeRequest{SystemPrompt: new("New.")}, true, true, nil},
		"hold, tried":              {fixedGate{gate: GateHold, verdict: TrialNoDifference}, UpdateAgentTypeRequest{SystemPrompt: new("New.")}, true, false, nil},
		"hold, another name":       {fixedGate{gate: GateHold}, UpdateAgentTypeRequest{Name: new("Other")}, true, false, nil},
		"hold, a right taken away": {fixedGate{gate: GateHold}, UpdateAgentTypeRequest{MCPTools: []string{}}, true, false, nil},
		"hold, a person goes on":   {fixedGate{gate: GateHold}, UpdateAgentTypeRequest{SystemPrompt: new("New."), UntriedReason: "Urgent."}, true, false, nil},
		"hold, an agent wants to":  {fixedGate{gate: GateHold}, UpdateAgentTypeRequest{SystemPrompt: new("New."), UntriedReason: "Urgent."}, false, false, errHeldNeedsPerson},
	} {
		t.Run(name, func(t *testing.T) {
			svc, repo := newModeTestService(t, "agents:write", "agents:read")
			at := seedModeAgentType(t, repo, IdentityModeAutonomous)
			svc.SetGates(tc.gate)
			kind := token.PrincipalTypeAgent
			if tc.person {
				kind = token.PrincipalTypeHuman
			}
			tc.req.ID = at.ID
			_, err := svc.UpdateAgentType(withPrincipalCtx(t.Context(), "t-1", kind, "user-1"), tc.req)
			var held *heldVersion
			if errors.As(err, &held) != tc.held || !tc.held && !errors.Is(err, tc.want) {
				t.Errorf("got %v, want held %t or %v", err, tc.held, tc.want)
			}
		})
	}
}

// The console tells a version that waits for its comparison from any other conflict.
func TestUpdateRoute_HeldVersion(t *testing.T) {
	svc, repo := newModeTestService(t, "agents:write", "agents:read")
	at := seedModeAgentType(t, repo, IdentityModeAutonomous)
	svc.SetGates(fixedGate{gate: GateHold, verdict: TrialWorse})
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(`{"system_prompt":"New."}`)).WithContext(withPrincipalCtx(t.Context(), "t-1", token.PrincipalTypeHuman, "user-1"))
	r.SetPathValue("id", at.ID)
	(&Controller{agentTypes: svc, logger: svc.logger}).handleUpdateAgentType(w, r)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"untried_version"`) || !strings.Contains(w.Body.String(), `"verdict":"worse"`) {
		t.Errorf("status %d, body %s", w.Code, w.Body)
	}
}

// What a process that died left behind must not hold up the comparisons of everybody.
func TestEvalWorker_LeftBehind(t *testing.T) {
	ago := func(d time.Duration) *time.Time { return new(time.Now().Add(-d)) }
	for name, tc := range map[string]struct {
		state   ResultState
		started *time.Time
		ended   *time.Time
		gone    bool
		want    ResultState
	}{
		"a check of a process that is gone":      {ResultChecking, ago(2 * time.Hour), ago(time.Hour), false, ResultError},
		"a check that may still run":             {ResultChecking, ago(time.Hour), ago(time.Minute), false, ResultChecking},
		"a run that another process just begins": {ResultRunning, ago(time.Second), nil, true, ResultRunning},
		"a run that never came to be":            {ResultRunning, ago(time.Hour), nil, true, ResultError},
	} {
		for _, state := range []TrialState{TrialStopped, TrialRunning} {
			b := newEvalBench(t, "a")
			b.trial.State, b.gone = state, tc.gone
			b.results = []EvalResult{{ID: "r", CaseID: "a", Revision: 1, RunID: "run-1", Side: sideBefore, Round: roundBase, State: tc.state, StartedAt: *tc.started, EndedAt: tc.ended}}
			types, _ := newModeTestService(t)
			w := &EvalWorker{store: b, runs: b, agents: b, logger: types.logger, now: time.Now}
			if err := w.advance(t.Context(), b.trial, true); err != nil {
				t.Fatal(err)
			}
			if got := b.results[0]; got.State != tc.want || !tc.gone && tc.want == ResultError && got.CostUSD != b.cost {
				t.Errorf("%s, comparison %s: %s, cost %v, want %s", name, state, got.State, got.CostUSD, tc.want)
			}
		}
	}
}

// A preparation that waits behind the runs of its own agent holds up nobody else.
func TestEvalWorker_BusyAgent(t *testing.T) {
	b := newEvalBench(t, "a", "b", "c")
	b.cases[0].Folder, b.cases[0].AgentTypeID = SealWaiting, "busy"
	b.cases[1].Folder, b.cases[1].AgentTypeID = SealWaiting, "free"
	b.full = "busy"
	b.trial.Cases = b.trial.Cases[2:]
	types, _ := newModeTestService(t)
	now := time.Now()
	w := &EvalWorker{store: b, runs: b, agents: b, logger: types.logger, now: func() time.Time { return now }}
	w.Step(t.Context())
	if b.cases[0].Folder != SealWaiting || b.cases[1].Folder != SealRunning || b.started != 0 {
		t.Fatalf("folders %s and %s, %d trials", b.cases[0].Folder, b.cases[1].Folder, b.started)
	}
	b.cases[1].folderBegan, b.seal = &now, RunStatePending
	w.now = func() time.Time { return now.Add(5 * time.Minute) }
	if w.Step(t.Context()); b.started != 1 {
		t.Error("a preparation that waits for its agent holds up a trial")
	}
	w.now = func() time.Time { return now.Add(2 * time.Hour) }
	if w.Step(t.Context()); b.cases[1].Folder != SealFailed || b.stopped != 1 {
		t.Errorf("after two hours the folder is %s", b.cases[1].Folder)
	}
}

// evalEnds is the store of the evals of an agent that is deleted.
type evalEnds struct {
	gateStore
	repo  *mockRepository
	ended []string
}

func (e *evalEnds) EndEvalsOf(_ context.Context, id string) error {
	e.ended = append(e.ended, id)
	return nil
}
func (e *evalEnds) GetTrialAgent(_ context.Context, id string) (*AgentType, error) {
	for _, at := range e.repo.agentTypes {
		if at.TrialOf == id && at.State != AgentTypeStateDeleted {
			return at, nil
		}
	}
	return nil, ErrNotFound
}

func TestDeleteAgentType_EndsItsEvals(t *testing.T) {
	repo := newMockRepository()
	seedDeleting(repo, "parent")
	repo.agentTypes["trial"] = &AgentType{ID: "trial", TenantID: "acme", Slug: "trial-parent", TrialOf: "parent", State: AgentTypeStateActive}
	svc := newGrantService(repo, &mockRuntime{})
	ends := &evalEnds{repo: repo}
	svc.SetGates(ends)
	svc.SetDeletionLocker(&memoryLocks{})
	svc.syncGrants(context.Background(), repo)
	awaitDeletions(svc)
	if !isGone(repo, "parent")() || !isGone(repo, "trial")() || !slices.Equal(ends.ended, []string{"parent", "trial"}) {
		t.Errorf("ended %v, the trial agent is gone: %t", ends.ended, isGone(repo, "trial")())
	}
}

// slowSeal takes its time to copy a folder.
type slowSeal struct {
	*setupSandboxes
	copying func()
}

func (s slowSeal) SaveSetup(ctx context.Context, runID, tenantID, key string, most int64) (int64, error) {
	s.copying()
	return s.setupSandboxes.SaveSetup(ctx, runID, tenantID, key, most)
}

type sealStore struct{ evalRuns }

func (sealStore) SealKeyOf(context.Context, string) (string, error) { return "key-1", nil }
func (sealStore) SealKept(context.Context, string) error            { return nil }

// Copying a large folder takes longer than a run may go without a sign of life.
func TestCheckFirst_VouchesWhileTheFolderIsKept(t *testing.T) {
	c := newCheckFixture(t, splitOutput{})
	check := c.store.checks[c.run.ID]
	check.Purpose = checkSeal
	beats := 0
	c.f.run.checks.beat = time.Millisecond
	c.f.run.setups = &setups{runtime: slowSeal{c.box, func() {
		before := c.store.beats.Load()
		for range 1000 {
			if c.store.beats.Load() > before+2 {
				beats++
				return
			}
			time.Sleep(time.Millisecond)
		}
	}}}
	c.f.run.SetEvals(sealStore{})
	if state := c.start(t); state != RunStateCompleted || beats != 1 || !c.box.volumes["key-1"] {
		t.Errorf("state %s, vouched for %d, kept %v: %v", state, beats, c.box.volumes, c.runErrors())
	}
}

// trialNotes is what the comparison of a run holds.
type trialNotes struct {
	evalRuns
	notes []GivenMemory
}

func (n trialNotes) TrialMemories(context.Context, string) ([]GivenMemory, error) {
	return slices.Clone(n.notes), nil
}

// The runs of a comparison work with the notes of the agent as they were when it began. Nothing they do counts for a note.
func TestTrial_WorksWithTheMemoriesOfItsAgent(t *testing.T) {
	f, repo, _, _ := newTestService(t)
	parent := seedModeAgentType(t, repo, IdentityModeAutonomous)
	trial := AgentType{ID: "trial-1", TenantID: "t-1", Slug: "trial-x", TrialOf: parent.ID, State: AgentTypeStateActive, IdentityMode: IdentityModeAutonomous}
	if err := repo.CreateAgentType(t.Context(), trial); err != nil {
		t.Fatal(err)
	}
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: trial.ID, State: RunStateActive, CreatedBy: evalRunCreator})
	owner := MemoryOwner{AgentTypeID: parent.ID}
	store := &memNotes{usable: []Memory{note("newer", owner, TrustPerson, 9, "Written since.")}}
	f.run.SetMemories(store)
	f.run.SetEvals(trialNotes{notes: []GivenMemory{
		{ID: "mem-a", MemoryOwner: owner, MemoryBody: MemoryBody{Text: "Run the tests with -p 1."}, Version: 1, Given: givenAtStart, State: MemoryActive},
		{ID: "mem-b", MemoryOwner: owner, MemoryBody: MemoryBody{Text: "The database needs Docker."}, Version: 1, State: MemoryActive}}})

	block, err := f.run.pickMemories(t.Context(), trial, Run{ID: "run-1"}, nil)
	if err != nil || !strings.Contains(block, "[mem-a] Run the tests") || strings.Contains(block, "mem-b") || !strings.Contains(block, "1 more did not fit") {
		t.Errorf("it starts with %q, %v", block, err)
	}
	for query, want := range map[string]string{"": "mem-a", "docker": "mem-b", "since": ""} {
		found, err := f.run.Recall(t.Context(), "run-1", query)
		got := ""
		for _, m := range found {
			got += m.ID
		}
		if err != nil || got != want {
			t.Errorf("a search for %q found %q, %v, want %q", query, got, err, want)
		}
	}
	if err = f.run.MemoryFeedback(t.Context(), "run-1", MemoryFeedbackBody{Memory: "mem-a", Feedback: FeedbackHelped}); !errors.Is(err, errTrialMemories) {
		t.Errorf("feedback: %v", err)
	}
	if len(store.given) != 0 || len(store.feedback) != 0 {
		t.Errorf("recorded %+v and %+v", store.given, store.feedback)
	}
	// The page of the run shows what it started with to who may read the agent.
	list, err := f.run.RunMemories(withPrincipalCtx(t.Context(), "t-1", token.PrincipalTypeHuman, "user-1"), "run-1")
	if err != nil || len(list.Memories) != 1 || list.Memories[0].ID != "mem-a" {
		t.Errorf("the page shows %+v, %v", list, err)
	}
}

func TestMemoriesToTry(t *testing.T) {
	f, _, _, _ := newTestService(t)
	store := &memNotes{}
	f.run.SetMemories(store)
	for i := range maxRunMemories + 1 {
		store.usable = append(store.usable, note(fmt.Sprintf("m%02d", i), ofAgent, TrustPerson, 1+i, "x"))
	}
	store.usable = append(store.usable, note("shop", ofShop, TrustPerson, 1, "x"))
	got, err := f.run.memoriesToTry(t.Context(), AgentType{ID: ofAgent.AgentTypeID})
	if err != nil || len(got) != maxRunMemories+1 || got[0] != (TrialMemory{ID: "m10", Version: 1, Start: true}) || got[maxRunMemories] != (TrialMemory{ID: "m00", Version: 1}) {
		t.Errorf("got %+v, %v", got, err)
	}
}
