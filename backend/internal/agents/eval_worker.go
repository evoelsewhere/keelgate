package agents

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	inference "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The worker of evals. It prepares the folders of cases and moves comparisons on, one run at a time over the whole
// install and only while no agent at work waits for its start. Everything it knows is in the store, so a restart goes on
// where the process before stopped.

const evalPoll = 5 * time.Second

// caseAsker asks a model the questions of a case about a run. It returns an answer for each question and what they cost.
type caseAsker interface {
	AskAbout(ctx context.Context, tenantID, model, runID string, questions []CaseQuestion) ([]CaseAnswer, float64, error)
}

// evalRunner is what the worker needs of the run service. *RunService implements it.
type evalRunner interface {
	startEvalRun(ctx context.Context, e evalRun) error
	checkTrialRun(ctx context.Context, runID, command string) (caseCheck, error)
	endTrialRun(ctx context.Context, run Run)
	stopTrialRun(ctx context.Context, runID string) error
	readTrialRun(ctx context.Context, runID string) (run *Run, costUSD float64, message string, err error)
	// budgetStop is the ceiling that stopped a run, nil when it could not be read. recorded is false until the run says that a
	// budget stopped it.
	budgetStop(ctx context.Context, runID string) (ceiling *inference.RunBudget, recorded bool, err error)
}

// EvalWorker moves cases and comparisons on.
type EvalWorker struct {
	store  evalStore
	runs   evalRunner
	agents interface {
		GetAgentType(ctx context.Context, id string) (*AgentType, error)
		GetTrialAgent(ctx context.Context, parentID string) (*AgentType, error)
	}
	asker  caseAsker
	logger logging.Logger
	now    func() time.Time
}

// NewEvalWorker builds the worker. asker may be nil, and then no question is asked.
func NewEvalWorker(store *PostgresRepository, runs *RunService, asker caseAsker, logger logging.Logger) *EvalWorker {
	return &EvalWorker{store: store, runs: runs, agents: store, asker: asker, logger: logger, now: time.Now}
}

// Start works until ctx ends.
func (w *EvalWorker) Start(ctx context.Context) {
	tick := time.NewTicker(evalPoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			w.Step(ctx)
		}
	}
}

// Step looks once at every case and comparison that is not finished.
func (w *EvalWorker) Step(ctx context.Context) {
	preparing, err := w.prepareCases(ctx)
	if err != nil {
		w.logger.Error(ctx, "preparing the cases of evals failed", logging.Field{Key: "error", Value: err.Error()})
	}
	trials, err := w.store.OpenEvalTrials(ctx)
	if err != nil {
		w.logger.Error(ctx, "listing the open comparisons failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	for _, t := range trials {
		if err := w.advance(ctx, t, preparing); err != nil {
			w.logger.Error(ctx, "moving a comparison on failed", logging.Field{Key: "trial_id", Value: t.ID}, logging.Field{Key: "error", Value: err.Error()})
		}
	}
}

// prepareCases starts the runs that make folders, and records why one failed. The run itself records one that is kept. It
// reports whether one works now: no trial starts beside it.
func (w *EvalWorker) prepareCases(ctx context.Context) (preparing bool, err error) {
	cases, err := w.store.UnpreparedCases(ctx)
	if err != nil {
		return false, err
	}
	var errs []error
	for _, c := range cases {
		if c.Folder == SealWaiting {
			continue
		}
		works, workErr := w.settleSeal(ctx, c)
		preparing, errs = preparing || works, append(errs, workErr)
	}
	if preparing {
		return true, errors.Join(errs...)
	}
	next, err := w.nextToPrepare(ctx, cases)
	if err != nil || next == nil {
		return false, errors.Join(append(errs, err)...)
	}
	return true, errors.Join(append(errs, w.beginSeal(ctx, *next))...)
}

// settleSeal records why the run that prepares a case failed, and reports whether it works now.
func (w *EvalWorker) settleSeal(ctx context.Context, c EvalCase) (works bool, err error) {
	age := startingFor
	if c.folderBegan != nil {
		age = w.now().Sub(*c.folderBegan)
	}
	state, message, err := w.store.SealOutcome(ctx, c.FolderRunID)
	switch {
	case errors.Is(err, ErrNotFound) && age < startingFor:
		return true, nil
	case errors.Is(err, ErrNotFound):
		return false, w.store.FailSeal(ctx, c.ID, "The run that prepared the folder is gone.")
	case err != nil:
		return true, err
	case state == RunStatePending && age > maxSealWait:
		return false, errors.Join(w.runs.stopTrialRun(ctx, c.FolderRunID),
			w.store.FailSeal(ctx, c.ID, "The agent had no free place for an hour. Prepare the folder again when it is less busy."))
	case state == RunStatePending:
		// It waits behind other runs of its agent, which must not hold up the evals of everybody.
		return age < startingFor, nil
	case !state.Terminal():
		return true, nil
	}
	// One that kept the folder set the case to ready before it ended.
	if message == "" {
		message = "The run that prepared the folder ended before it was kept."
	}
	return false, w.store.FailSeal(ctx, c.ID, message)
}

// nextToPrepare is the first case that waits for its folder and whose agent has a place free, nil while a run of an agent
// waits. Folders are made one at a time and after the work of agents, as the trials: a small host has room for one
// sandbox more.
func (w *EvalWorker) nextToPrepare(ctx context.Context, cases []EvalCase) (*EvalCase, error) {
	for i, c := range cases {
		if c.Folder != SealWaiting {
			continue
		}
		if waits, err := w.store.WorkWaits(ctx); err != nil || waits {
			return nil, err
		}
		if room, err := w.store.AgentHasRoom(ctx, c.AgentTypeID); err != nil || room {
			return &cases[i], err
		}
	}
	return nil, nil
}

func (w *EvalWorker) beginSeal(ctx context.Context, c EvalCase) error {
	at, err := w.agents.GetAgentType(ctx, c.AgentTypeID)
	if errors.Is(err, ErrNotFound) {
		return w.store.FailSeal(ctx, c.ID, "The agent is gone.")
	}
	if err != nil {
		return err
	}
	runID := newEvalRunID()
	// Each preparation has a key of its own, so that a trial never starts from half of a new folder.
	begun, err := w.store.BeginSeal(ctx, c.ID, runID, strings.ReplaceAll(runID, "-", ""))
	if err != nil || !begun {
		return err
	}
	err = w.runs.startEvalRun(ctx, evalRun{id: runID, agent: *at, message: "Prepare the folder of the case " + c.Name + ".",
		command: sealCommand(c.PrepareCommand), purpose: checkSeal})
	if atFactoryLimit(err) {
		return w.store.FailSeal(ctx, c.ID, notStarted(err))
	}
	if err != nil {
		return errors.Join(err, w.store.FailSeal(ctx, c.ID, "The run that prepares the folder could not start."))
	}
	return nil
}

// advance settles the run of a comparison that finished, and starts the next one or ends the comparison.
func (w *EvalWorker) advance(ctx context.Context, t EvalTrial, preparing bool) error {
	results, err := w.store.EvalResults(ctx, t.ID)
	if err != nil {
		return err
	}
	if !t.open() {
		return w.dropRuns(ctx, results)
	}
	stored, err := w.store.EvalCases(ctx, t.TenantID, t.AgentTypeID)
	if err != nil {
		return err
	}
	cases := map[string]EvalCase{}
	for _, c := range stored {
		cases[c.ID] = c
	}
	spent, stops := 0.0, ""
	for i := range results {
		if r := &results[i]; r.State == ResultRunning || r.State == ResultChecking {
			settled, settleErr := w.settle(ctx, t, cases[r.CaseID], r)
			if settleErr != nil || !settled {
				return settleErr
			}
		}
		spent, stops = spent+results[i].CostUSD, cmp.Or(results[i].stops, stops)
	}
	next, verdicts, err := w.plan(ctx, t, cases, results)
	if err != nil {
		return err
	}
	t.Verdicts = verdicts
	switch {
	case next == nil:
		t.State, t.Verdict = TrialDone, trialVerdict(slices.Collect(maps.Values(verdicts)))
	case stops != "":
		t.State, t.StopReason = TrialStopped, stops
	case spent >= t.LimitUSD:
		t.State, t.StopReason = TrialStopped, t.limitReached()
	case preparing:
		return nil
	default:
		return w.begin(ctx, t, cases[next.CaseID], *next)
	}
	_, err = w.store.EndEvalTrial(ctx, t)
	return err
}

// plan returns the next run of a comparison, nil when it needs none, and the verdicts on the cases that have one.
func (w *EvalWorker) plan(ctx context.Context, t EvalTrial, cases map[string]EvalCase, results []EvalResult) (*EvalResult, map[string]CaseVerdict, error) {
	verdicts := map[string]CaseVerdict{}
	var next *EvalResult
	for _, c := range t.Cases {
		step, verdict, err := w.nextOf(ctx, t, c, cases[c.ID], results)
		switch {
		case err != nil:
			return nil, nil, err
		case step == nil:
			verdicts[c.ID] = verdict
		case next == nil:
			next = &EvalResult{ID: newEvalID("result"), TenantID: t.TenantID, TrialID: t.ID, CaseID: c.ID, Revision: c.Revision,
				VersionKey: t.AfterKey, Side: step.side, Round: step.round, RunID: newEvalRunID()}
			if step.side == sideBefore {
				next.VersionKey = t.BeforeKey
			}
		}
	}
	return next, verdicts, nil
}

// dropRuns stops the run of a comparison that a person stopped, so that the next comparison can go on.
func (w *EvalWorker) dropRuns(ctx context.Context, results []EvalResult) error {
	var errs []error
	for i := range results {
		r := &results[i]
		if r.State != ResultRunning && !w.abandoned(r) {
			continue
		}
		err := w.runs.stopTrialRun(ctx, r.RunID)
		if errors.Is(err, ErrNotFound) && w.starting(r) {
			continue
		}
		if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrConflict) {
			errs = append(errs, err)
			continue
		}
		w.readCost(ctx, r)
		_, err = w.finish(ctx, r, ResultError, false, "The comparison was stopped.")
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// starting is true for a result whose run may be about to be created: the process that recorded it does that next.
func (w *EvalWorker) starting(r *EvalResult) bool { return w.now().Sub(r.StartedAt) < startingFor }

// abandoned is true for a result whose check nobody can still be running.
func (w *EvalWorker) abandoned(r *EvalResult) bool {
	return r.State == ResultChecking && (r.EndedAt == nil || w.now().Sub(*r.EndedAt) >= staleCheckingAfter)
}

// readCost notes what a run cost that ends without a result. The limit of the comparison counts it.
func (w *EvalWorker) readCost(ctx context.Context, r *EvalResult) {
	if _, cost, _, err := w.runs.readTrialRun(ctx, r.RunID); err == nil {
		r.CostUSD = cost
	}
}

// nextOf is the next step of one case, or its verdict.
func (w *EvalWorker) nextOf(ctx context.Context, t EvalTrial, c TrialCase, stored EvalCase, results []EvalResult) (*evalStep, CaseVerdict, error) {
	if stored.ID == "" || stored.Revision != c.Revision || stored.Folder != SealReady {
		return nil, CaseBroken, nil
	}
	base, err := w.store.EarlierResults(ctx, c.ID, c.Revision, t.BeforeKey, t.ID, t.CreatedAt.Add(-baseResultsFor))
	if err != nil {
		return nil, "", err
	}
	tallied, errs, _ := tallyOf(c.ID, base, results)
	if errs >= maxCaseErrors {
		return nil, CaseBroken, nil
	}
	step, verdict := tallied.next()
	return step, verdict, nil
}

func (w *EvalWorker) begin(ctx context.Context, t EvalTrial, c EvalCase, next EvalResult) error {
	if waits, err := w.store.WorkWaits(ctx); err != nil || waits {
		return err
	}
	_, err := w.agents.GetAgentType(ctx, t.AgentTypeID)
	var at *AgentType
	if err == nil {
		at, err = w.agents.GetTrialAgent(ctx, t.AgentTypeID)
	}
	if errors.Is(err, ErrNotFound) {
		t.State, t.StopReason = TrialStopped, "The agent is gone."
		_, err = w.store.EndEvalTrial(ctx, t)
		return err
	}
	if err != nil {
		return err
	}
	begun, err := w.store.BeginEvalResult(ctx, next)
	if err != nil || !begun {
		return err
	}
	err = w.runs.startEvalRun(ctx, evalRun{id: next.RunID, agent: *at, message: c.Message, command: trialCommand, purpose: checkTrial, graderModel: t.GraderModel})
	if atFactoryLimit(err) {
		// The next run would be refused too, so the comparison ends and says why.
		next.State, next.Output = ResultError, notStarted(err)
		t.State, t.StopReason = TrialStopped, notStarted(err)
		_, endErr := w.store.EndEvalTrial(ctx, t)
		return errors.Join(endErr, w.store.EndEvalResult(ctx, next))
	}
	if err != nil {
		next.State, next.Output = ResultError, "The run could not start."
		return errors.Join(err, w.store.EndEvalResult(ctx, next))
	}
	return nil
}

// settle looks at the run of a result, and reports whether the result is final.
func (w *EvalWorker) settle(ctx context.Context, t EvalTrial, c EvalCase, r *EvalResult) (bool, error) {
	if r.State == ResultChecking {
		// Another replica checks it, or one that is gone did.
		if !w.abandoned(r) {
			return false, nil
		}
		w.readCost(ctx, r)
		return w.finish(ctx, r, ResultError, false, "The check was cut short.")
	}
	run, cost, message, err := w.runs.readTrialRun(ctx, r.RunID)
	if errors.Is(err, ErrNotFound) && w.starting(r) {
		return false, nil
	}
	if errors.Is(err, ErrNotFound) {
		return w.finish(ctx, r, ResultError, false, "The run is gone.")
	}
	if err != nil {
		return false, err
	}
	r.CostUSD = cost
	switch {
	case run.State == RunStateIdle:
		return w.check(ctx, t, c, *run, r)
	case run.State == RunStateBudgetExhausted:
		return w.settleBudget(ctx, t, *run, r)
	case run.State.Terminal():
		if message == "" {
			message = "The run ended before its result could be checked."
		}
		return w.finish(ctx, r, ResultError, false, message)
	case run.StartedAt != nil && w.now().Sub(*run.StartedAt) > maxTrialRunTime:
		if err = w.runs.stopTrialRun(ctx, run.ID); err != nil && !errors.Is(err, ErrNotFound) {
			return false, err
		}
		return w.finish(ctx, r, ResultDone, false, "The run was not done after "+maxTrialRunTime.String()+".")
	}
	return false, nil
}

// settleBudget settles a run that a budget stopped. The version failed only when that was the agent's own limit for a run,
// which each run at work has too. Any other budget says nothing about the version, and it would stop the next run as well.
func (w *EvalWorker) settleBudget(ctx context.Context, t EvalTrial, run Run, r *EvalResult) (bool, error) {
	ceiling, recorded, err := w.runs.budgetStop(ctx, run.ID)
	if err != nil || !recorded && run.CompletedAt != nil && w.now().Sub(*run.CompletedAt) < startingFor {
		return false, err
	}
	switch {
	case ceiling == nil:
		return w.finish(ctx, r, ResultError, false, "A budget stopped the run, and it is not known which one.")
	case ceiling.Window != runWindow:
		r.stops = "A budget outside of the comparison is used up, so no run can go on."
	case ceiling.LimitUSD < t.LimitUSD-limitStep:
		return w.finish(ctx, r, ResultDone, false, "The run used up its budget before it was done.")
	default:
		r.stops = t.limitReached()
	}
	return w.finish(ctx, r, ResultError, false, "The run was stopped before it was done. "+r.stops)
}

// limitReached is why a comparison stops at its own limit.
func (t EvalTrial) limitReached() string {
	return fmt.Sprintf("It reached its limit of %.2f USD.", t.LimitUSD)
}

// check runs the check of a case where its run worked, asks its questions and ends the run.
func (w *EvalWorker) check(ctx context.Context, t EvalTrial, c EvalCase, run Run, r *EvalResult) (bool, error) {
	claimed, err := w.store.ClaimEvalResult(ctx, r.ID)
	if err != nil || !claimed {
		return false, err
	}
	defer w.runs.endTrialRun(context.WithoutCancel(ctx), run)
	out, err := w.runs.checkTrialRun(ctx, run.ID, c.CheckCommand)
	if err != nil {
		return w.finish(ctx, r, ResultError, false, "The check could not run: "+err.Error())
	}
	if t.GraderModel != "" && w.asker != nil && len(c.Questions) > 0 {
		r.Answers, r.questionsUSD, err = w.asker.AskAbout(ctx, t.TenantID, t.GraderModel, run.ID, c.Questions)
		if r.CostUSD += r.questionsUSD; err != nil {
			// The answers advise. A result without them stands.
			w.logger.Warn(ctx, "the questions of a case were not answered", logging.Field{Key: "run_id", Value: run.ID}, logging.Field{Key: "error", Value: err.Error()})
			r.Answers = nil
			for _, q := range c.Questions {
				r.Answers = append(r.Answers, CaseAnswer{Question: q.Question, Verdict: "error"})
			}
		}
	}
	return w.finish(ctx, r, ResultDone, out.passed, out.output)
}

// finish writes the end of a result. It does so also while the process ends: a result left open holds up every comparison.
func (w *EvalWorker) finish(ctx context.Context, r *EvalResult, state ResultState, passed bool, output string) (bool, error) {
	r.State, r.Output = state, endOf(output, maxCaseOutput)
	if state == ResultDone {
		r.Passed = &passed
	}
	if err := w.store.EndEvalResult(context.WithoutCancel(ctx), *r); err != nil {
		return false, err
	}
	return true, nil
}

// endOf is the last n bytes of s as valid text.
func endOf(s string, n int) string {
	if len(s) > n {
		s = s[len(s)-n:]
	}
	return strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "")
}

// readTrialRun returns the run of a trial, started when it got its first message, what it cost so far and the last error it reported.
func (s *RunService) readTrialRun(ctx context.Context, runID string) (*Run, float64, string, error) {
	run, err := s.repo.GetRun(ctx, runID)
	if err != nil {
		return nil, 0, "", err
	}
	usage, err := s.repo.RunUsageTotals(ctx, run.TenantID, []string{runID})
	if err != nil {
		return nil, 0, "", fmt.Errorf("read what a trial cost: %w", err)
	}
	// The time of a trial counts from its first message. Before it, the run may have waited for a host without memory.
	if s.evals != nil {
		if run.StartedAt, err = s.evals.WorksSince(ctx, runID); err != nil {
			return nil, 0, "", err
		}
	}
	_, message, err := s.evalOutcome(ctx, runID)
	return run, usage[runID].CostUSD, message, err
}

// runWindow is the window of a ceiling that bounds one run.
const runWindow = "run"

func (s *RunService) budgetStop(ctx context.Context, runID string) (ceiling *inference.RunBudget, recorded bool, err error) {
	events, err := s.repo.ListRunEvents(ctx, runID, 0)
	if err != nil {
		return nil, false, fmt.Errorf("read what stopped a trial: %w", err)
	}
	for _, e := range slices.Backward(events) {
		var p runStatePayload
		if e.EventType == "run_state" && json.Unmarshal(e.Payload, &p) == nil && p.State == RunStateBudgetExhausted {
			return p.Budget, true, nil
		}
	}
	return nil, false, nil
}

func (s *RunService) evalOutcome(ctx context.Context, runID string) (RunState, string, error) {
	reader, ok := s.evals.(interface {
		SealOutcome(ctx context.Context, runID string) (RunState, string, error)
	})
	if !ok {
		return "", "", nil
	}
	return reader.SealOutcome(ctx, runID)
}

// stopTrialRun stops a run that takes too long.
func (s *RunService) stopTrialRun(ctx context.Context, runID string) error {
	run, err := s.repo.TerminateRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.InstanceID != "" {
		if target, err := s.instanceTarget(ctx, run.InstanceID); err == nil {
			s.closeSession(ctx, target, runID)
		}
	}
	s.deprovisionSandbox(ctx, run)
	return nil
}
