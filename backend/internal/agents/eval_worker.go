package agents

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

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
	if err := w.prepareCases(ctx); err != nil {
		w.logger.Error(ctx, "preparing the cases of evals failed", logging.Field{Key: "error", Value: err.Error()})
	}
	trials, err := w.store.OpenEvalTrials(ctx)
	if err != nil {
		w.logger.Error(ctx, "listing the open comparisons failed", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	for _, t := range trials {
		if err := w.advance(ctx, t); err != nil {
			w.logger.Error(ctx, "moving a comparison on failed", logging.Field{Key: "trial_id", Value: t.ID}, logging.Field{Key: "error", Value: err.Error()})
		}
	}
}

// prepareCases starts the runs that make folders, and records why one failed. The run itself records one that is kept.
func (w *EvalWorker) prepareCases(ctx context.Context) error {
	cases, err := w.store.UnpreparedCases(ctx)
	if err != nil {
		return err
	}
	var errs []error
	var next *EvalCase
	running := false
	for i, c := range cases {
		if c.Folder == SealWaiting {
			if next == nil {
				next = &cases[i]
			}
			continue
		}
		running = true
		state, message, err := w.store.SealOutcome(ctx, c.FolderRunID)
		switch {
		case errors.Is(err, ErrNotFound):
			errs = append(errs, w.store.FailSeal(ctx, c.ID, "The run that prepared the folder is gone."))
		case err != nil:
			errs = append(errs, err)
		case state.Terminal():
			// One that kept the folder set the case to ready before it ended.
			if message == "" {
				message = "The run that prepared the folder ended before it was kept."
			}
			errs = append(errs, w.store.FailSeal(ctx, c.ID, message))
		}
	}
	if next == nil || running {
		return errors.Join(errs...)
	}
	// One at a time and after the work of agents, as the trials: a small host has room for one sandbox more.
	if waits, err := w.store.WorkWaits(ctx); err != nil || waits {
		return errors.Join(append(errs, err)...)
	}
	return errors.Join(append(errs, w.beginSeal(ctx, *next))...)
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
	if err != nil {
		return errors.Join(err, w.store.FailSeal(ctx, c.ID, "The run that prepares the folder could not start."))
	}
	return nil
}

// advance settles the run of a comparison that finished, and starts the next one or ends the comparison.
func (w *EvalWorker) advance(ctx context.Context, t EvalTrial) error {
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
	spent := 0.0
	for i := range results {
		if r := &results[i]; r.State == ResultRunning || r.State == ResultChecking {
			settled, settleErr := w.settle(ctx, t, cases[r.CaseID], r)
			if settleErr != nil || !settled {
				return settleErr
			}
		}
		spent += results[i].CostUSD
	}
	next, verdicts, err := w.plan(ctx, t, cases, results)
	if err != nil {
		return err
	}
	t.Verdicts = verdicts
	switch {
	case next == nil:
		t.State, t.Verdict = TrialDone, trialVerdict(slices.Collect(maps.Values(verdicts)))
	case spent >= t.LimitUSD:
		t.State, t.StopReason = TrialStopped, fmt.Sprintf("It reached its limit of %.2f USD.", t.LimitUSD)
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
		if r := &results[i]; r.State == ResultRunning {
			if err := w.runs.stopTrialRun(ctx, r.RunID); err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrConflict) {
				errs = append(errs, err)
				continue
			}
			_, err := w.finish(ctx, r, ResultError, false, "The comparison was stopped.")
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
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
	if preparing, err := w.store.UnpreparedCases(ctx); err != nil || len(preparing) > 0 {
		return err
	}
	at, err := w.agents.GetTrialAgent(ctx, t.AgentTypeID)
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
	err = w.runs.startEvalRun(ctx, evalRun{id: next.RunID, agent: *at, message: c.Message, command: trialCommand, purpose: checkTrial})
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
		if r.EndedAt != nil && w.now().Sub(*r.EndedAt) < staleCheckingAfter {
			return false, nil
		}
		return w.finish(ctx, r, ResultError, false, "The check was cut short.")
	}
	run, cost, message, err := w.runs.readTrialRun(ctx, r.RunID)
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
		return w.finish(ctx, r, ResultDone, false, "The run used up its budget before it was done.")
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
		var cost float64
		r.Answers, cost, err = w.asker.AskAbout(ctx, t.TenantID, t.GraderModel, run.ID, c.Questions)
		if r.CostUSD += cost; err != nil {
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

func (w *EvalWorker) finish(ctx context.Context, r *EvalResult, state ResultState, passed bool, output string) (bool, error) {
	r.State, r.Output = state, endOf(output, maxCaseOutput)
	if state == ResultDone {
		r.Passed = &passed
	}
	if err := w.store.EndEvalResult(ctx, *r); err != nil {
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

// readTrialRun returns the run of a trial, what it cost so far and the last error it reported.
func (s *RunService) readTrialRun(ctx context.Context, runID string) (*Run, float64, string, error) {
	run, err := s.repo.GetRun(ctx, runID)
	if err != nil {
		return nil, 0, "", err
	}
	usage, err := s.repo.RunUsageTotals(ctx, run.TenantID, []string{runID})
	if err != nil {
		return nil, 0, "", fmt.Errorf("read what a trial cost: %w", err)
	}
	_, message, err := s.evalOutcome(ctx, runID)
	return run, usage[runID].CostUSD, message, err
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
