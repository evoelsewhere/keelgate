package agents

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// evalStore is the storage of evals. *PostgresRepository implements it.
type evalStore interface {
	EvalCases(ctx context.Context, tenantID, agentTypeID string) ([]EvalCase, error)
	EvalCase(ctx context.Context, tenantID, id string) (*EvalCase, error)
	CreateEvalCase(ctx context.Context, c EvalCase) error
	PutEvalCase(ctx context.Context, c EvalCase, saw int, again bool) error
	ArchiveEvalCase(ctx context.Context, tenantID, id string) error
	UnpreparedCases(ctx context.Context) ([]EvalCase, error)
	BeginSeal(ctx context.Context, caseID, runID, key string) (bool, error)
	FailSeal(ctx context.Context, caseID, message string) error
	SealOutcome(ctx context.Context, runID string) (state RunState, message string, err error)

	EvalTrials(ctx context.Context, tenantID, agentTypeID string, limit int) ([]EvalTrial, error)
	EvalTrial(ctx context.Context, tenantID, id string) (*EvalTrial, error)
	OpenEvalTrials(ctx context.Context) ([]EvalTrial, error)
	CreateEvalTrial(ctx context.Context, t EvalTrial) error
	EndEvalTrial(ctx context.Context, t EvalTrial) (bool, error)
	EvalResults(ctx context.Context, trialID string) ([]EvalResult, error)
	EarlierResults(ctx context.Context, caseID string, revision int, versionKey, exceptTrial string, since time.Time) ([]bool, error)
	BeginEvalResult(ctx context.Context, e EvalResult) (bool, error)
	ClaimEvalResult(ctx context.Context, id string) (bool, error)
	EndEvalResult(ctx context.Context, e EvalResult) error
	WorkWaits(ctx context.Context) (bool, error)
	AgentHasRoom(ctx context.Context, agentTypeID string) (bool, error)

	EvalGateOf(ctx context.Context, agentTypeID string) (EvalGate, error)
	SetEvalGate(ctx context.Context, tenantID, agentTypeID string, gate EvalGate, by string) error
	VerdictOn(ctx context.Context, agentTypeID, versionKey string) (TrialVerdict, error)
}

// EvalService manages the cases and comparisons of agents.
type EvalService struct {
	store  evalStore
	types  *AgentTypeService
	runs   *RunService
	authz  *Authz
	logger logging.Logger
	now    func() time.Time
}

// NewEvalService builds the service.
func NewEvalService(store evalStore, types *AgentTypeService, runs *RunService, authz *Authz, logger logging.Logger) *EvalService {
	return &EvalService{store: store, types: types, runs: runs, authz: authz, logger: logger, now: time.Now}
}

func newEvalID(kind string) string {
	id := uuid.New()
	return kind + "-" + hex.EncodeToString(id[:8])
}

// writable returns the agent when the caller is a person who may change it, and it can be tried. A case runs commands with
// the agent's access and a comparison spends money, so an agent may begin neither.
func (s *EvalService) writable(ctx context.Context, agentTypeID string) (*AgentType, error) {
	if !isPerson(ctx) {
		return nil, fmt.Errorf("%w: only a person may change cases and begin comparisons", ErrForbidden)
	}
	at, err := s.types.GetAgentType(ctx, agentTypeID)
	if err != nil {
		return nil, err
	}
	if err = s.authz.checkAgentWrite(ctx, *at); err != nil {
		return nil, err
	}
	if at.State == AgentTypeStateDeleting {
		return nil, fmt.Errorf("%w: the agent is being deleted", ErrEvalConflict)
	}
	if at.IsDelegated() {
		return nil, fmt.Errorf("%w: an agent that works with a person's access cannot be tried without that person", ErrInvalidEval)
	}
	return at, nil
}

// EvalOverview is what the page of an agent's evals shows.
type EvalOverview struct {
	Cases  []EvalCase  `json:"cases"`
	Trials []EvalTrial `json:"trials"`
	Gate   EvalGate    `json:"gate"`
	// Now is the version the agent works by, and Verdict what the last comparison that tried it said.
	Now      AgentVersion `json:"now"`
	Verdict  TrialVerdict `json:"verdict"`
	CanWrite bool         `json:"can_write"`
	// CanTry is false for an agent that works with a person's access.
	CanTry bool `json:"can_try"`
	// CanApply is false for an agent that is changed in a file or a repository.
	CanApply bool `json:"can_apply"`
	MaxCases int  `json:"max_cases"`
}

// Overview returns the cases, the latest comparisons and the gate of an agent.
func (s *EvalService) Overview(ctx context.Context, agentTypeID string) (*EvalOverview, error) {
	at, err := s.types.GetAgentType(ctx, agentTypeID)
	if err != nil {
		return nil, err
	}
	out := &EvalOverview{Now: versionOfAgent(*at), CanTry: !at.IsDelegated(), MaxCases: maxEvalCases,
		CanApply: refuseAPIWrite(ctx, s.types.authoring, at.TenantID, at.Source) == nil}
	out.CanWrite = isPerson(ctx) && s.authz.checkAgentWrite(ctx, *at) == nil
	if out.Cases, err = s.store.EvalCases(ctx, at.TenantID, at.ID); err != nil {
		return nil, err
	}
	if out.Trials, err = s.store.EvalTrials(ctx, at.TenantID, at.ID, listedTrials); err != nil {
		return nil, err
	}
	for i := range out.Trials {
		out.Trials[i].Changes = versionChanges(out.Trials[i].Before, out.Trials[i].After)
	}
	if out.Gate, err = s.store.EvalGateOf(ctx, at.ID); err != nil {
		return nil, err
	}
	out.Verdict, err = s.store.VerdictOn(ctx, at.ID, out.Now.key(*at))
	return out, err
}

func versionChanges(before, after AgentVersion) []ConfigChange {
	if before == after {
		return []ConfigChange{}
	}
	config := func(v AgentVersion) agentConfig {
		return agentConfig{SystemPrompt: v.Instructions, Model: v.Model, ReasoningEffort: v.ReasoningEffort, Framework: string(v.Framework)}
	}
	return configChanges(config(before), config(after))
}

// CreateCase stores a case and has its folder made.
func (s *EvalService) CreateCase(ctx context.Context, agentTypeID string, w CaseWrite) (*EvalCase, error) {
	at, err := s.writable(ctx, agentTypeID)
	if err != nil {
		return nil, err
	}
	body, err := w.clean()
	if err != nil {
		return nil, err
	}
	if w.FromRunID != "" {
		// The run is a note of where the case comes from, and one the caller cannot read is no source.
		run, readErr := s.runs.GetRun(ctx, w.FromRunID)
		if readErr != nil || run.AgentTypeID != at.ID {
			return nil, fmt.Errorf("%w: from_run_id is not a run of this agent that you may read", ErrInvalidEval)
		}
	}
	c := EvalCase{ID: newEvalID("case"), TenantID: at.TenantID, AgentTypeID: at.ID, CaseBody: body, FromRunID: w.FromRunID, CreatedBy: callerSubject(ctx)}
	if err = s.store.CreateEvalCase(ctx, c); err != nil {
		return nil, err
	}
	return s.store.EvalCase(ctx, at.TenantID, c.ID)
}

// caseFor loads a case for a change by a person who may change its agent.
func (s *EvalService) caseFor(ctx context.Context, id string) (*EvalCase, error) {
	c, err := s.store.EvalCase(ctx, tenantFromContext(ctx), id)
	if err != nil {
		return nil, err
	}
	if _, err = s.writable(ctx, c.AgentTypeID); err != nil {
		return nil, err
	}
	return c, nil
}

// ChangeCase replaces the content of a case. The results of a case that changed for its trials do not count any more.
func (s *EvalService) ChangeCase(ctx context.Context, id string, w CaseChange) (*EvalCase, error) {
	c, err := s.caseFor(ctx, id)
	if err != nil {
		return nil, err
	}
	body, err := w.clean()
	if err != nil {
		return nil, err
	}
	if w.UpdatedAt != nil && !w.UpdatedAt.Equal(c.UpdatedAt) {
		return nil, errCaseChanged
	}
	again := body.PrepareCommand != c.PrepareCommand || c.Folder == SealFailed
	if !body.sameTrial(c.CaseBody) {
		c.Revision++
	}
	c.CaseBody = body
	if err = s.store.PutEvalCase(ctx, *c, w.Revision, again); err != nil {
		return nil, err
	}
	return s.store.EvalCase(ctx, c.TenantID, id)
}

// PrepareCase makes the folder of a case again, for one that failed or whose sources changed.
func (s *EvalService) PrepareCase(ctx context.Context, id string) (*EvalCase, error) {
	c, err := s.caseFor(ctx, id)
	if err != nil {
		return nil, err
	}
	saw := c.Revision
	c.Revision++
	if err = s.store.PutEvalCase(ctx, *c, saw, true); err != nil {
		return nil, err
	}
	return s.store.EvalCase(ctx, c.TenantID, id)
}

// RemoveCase takes a case out of the set. The comparisons that used it keep their results.
func (s *EvalService) RemoveCase(ctx context.Context, id string) error {
	ctx, span := agentsTracer.Start(ctx, "agents.RemoveEvalCase")
	defer span.End()

	c, err := s.caseFor(ctx, id)
	if err != nil {
		return err
	}
	if err = s.store.ArchiveEvalCase(ctx, c.TenantID, id); err != nil {
		return err
	}
	if c.SealKey != "" && s.runs.setups != nil {
		if err = s.runs.setups.runtime.RemoveSetup(ctx, c.SealKey); err != nil {
			s.logger.Warn(ctx, "removing the folder of a case failed; the sweep removes it", logging.Field{Key: "case_id", Value: id}, logging.Field{Key: "error", Value: err.Error()})
		}
	}
	return nil
}

// TrialWrite is the body of a new comparison. A field of the version left out is the agent's own.
type TrialWrite struct {
	Instructions    *string         `json:"instructions"`
	Model           *string         `json:"model"`
	ReasoningEffort *effort.Level   `json:"reasoning_effort"`
	Framework       *AgentFramework `json:"framework"`
	// Digest takes the version from one that the agent's runs had, in place of the fields above.
	Digest string `json:"digest"`
	// GraderModel answers the questions of the cases. Without it they are not asked.
	GraderModel string  `json:"grader_model"`
	LimitUSD    float64 `json:"limit_usd"`
}

// version is the version that w names for at.
func (s *EvalService) version(ctx context.Context, at AgentType, w TrialWrite) (AgentVersion, error) {
	v := versionOfAgent(at)
	if w.Digest != "" {
		if s.types.configs == nil {
			return v, ErrNotFound
		}
		versions, err := s.types.configs.AgentConfigVersions(ctx, at.TenantID, at.ID, maxConfigVersions)
		if err != nil {
			return v, err
		}
		i := slices.IndexFunc(versions, func(c configVersion) bool { return c.Digest == w.Digest })
		if i < 0 || versions[i].Config == nil {
			return v, fmt.Errorf("%w: digest names no version of this agent whose content was kept", ErrInvalidEval)
		}
		c := *versions[i].Config
		return AgentVersion{Instructions: c.SystemPrompt, Model: c.Model, ReasoningEffort: c.ReasoningEffort, Framework: AgentFramework(c.Framework)}, nil
	}
	req := UpdateAgentTypeRequest{SystemPrompt: w.Instructions, ModelID: w.Model, ReasoningEffort: w.ReasoningEffort, Framework: w.Framework}
	// The rules of an edit hold for a version that is only tried: one that could not be saved is not worth a trial.
	if err := s.types.validateAgentTypeUpdate(ctx, &at, req); err != nil {
		return v, err
	}
	applyAgentTypeUpdates(&at, req)
	return versionOfAgent(at), nil
}

// Compare begins a comparison of the agent as it works now with another version, over all its cases.
func (s *EvalService) Compare(ctx context.Context, agentTypeID string, w TrialWrite) (*EvalTrial, error) {
	ctx, span := agentsTracer.Start(ctx, "agents.CompareVersions")
	defer span.End()

	at, err := s.writable(ctx, agentTypeID)
	if err != nil {
		return nil, err
	}
	if w.LimitUSD == 0 {
		w.LimitUSD = defaultTrialUSD
	}
	if w.LimitUSD < 0 || w.LimitUSD > maxTrialUSD {
		return nil, fmt.Errorf("%w: limit_usd must be more than 0 and at most %d", ErrInvalidEval, maxTrialUSD)
	}
	after, err := s.version(ctx, *at, w)
	if err != nil {
		return nil, err
	}
	before := versionOfAgent(*at)
	t := EvalTrial{ID: newEvalID("trial"), TenantID: at.TenantID, AgentTypeID: at.ID, Before: before, After: after,
		BeforeKey: before.key(*at), AfterKey: after.key(*at), GraderModel: strings.TrimSpace(w.GraderModel), LimitUSD: w.LimitUSD, CreatedBy: callerSubject(ctx)}
	if err = s.begin(ctx, *at, &t); err != nil {
		return nil, err
	}
	if t.GraderModel != "" {
		if err = s.types.syncModelGrant(ctx, at.TenantID); err != nil {
			// The reconcile of the grant sets it within ten minutes. Until then the questions stay unanswered.
			s.logger.Warn(ctx, "granting the model of a comparison's questions failed", logging.Field{Key: "trial_id", Value: t.ID}, logging.Field{Key: "error", Value: err.Error()})
		}
	}
	return s.Trial(ctx, t.ID)
}

// begin records a comparison once its trial agent may call the models of both versions. Two requests at once take turns: the
// second would change the models of the first.
func (s *EvalService) begin(ctx context.Context, at AgentType, t *EvalTrial) error {
	if s.types.deletionLocks != nil {
		held, release, ok, err := s.types.deletionLocks.TryLock(ctx, "evals/"+at.ID)
		if err != nil {
			return fmt.Errorf("take the lock of an agent's comparisons: %w", err)
		}
		if !ok {
			return fmt.Errorf("%w: another request begins a comparison of this agent", ErrEvalConflict)
		}
		defer release()
		ctx = held
	}
	if err := s.prepareTrial(ctx, at, t); err != nil {
		return err
	}
	perRun := t.LimitUSD
	if at.Budget != nil && at.Budget.PerRunLimitUSD > 0 {
		perRun = min(perRun, at.Budget.PerRunLimitUSD)
	}
	if _, err := s.types.EnsureTrialAgent(ctx, at, []string{t.Before.Model, t.After.Model}, perRun); err != nil {
		return err
	}
	return s.store.CreateEvalTrial(ctx, *t)
}

// prepareTrial refuses a comparison that cannot run and gives it its cases.
func (s *EvalService) prepareTrial(ctx context.Context, at AgentType, t *EvalTrial) error {
	// Before the trial agent takes the models of this comparison, which one that runs may not call.
	latest, err := s.store.EvalTrials(ctx, at.TenantID, at.ID, 1)
	if err != nil {
		return err
	}
	if len(latest) > 0 && latest[0].open() {
		return fmt.Errorf("%w: a comparison of this agent runs already", ErrEvalConflict)
	}
	if t.GraderModel != "" {
		if err = s.types.mayUseModel(ctx, t.GraderModel); err != nil {
			return err
		}
		// Nothing else of the agent is asked for here: a trial does without its connections.
		asks := AgentType{TenantID: at.TenantID, FactoryID: factoryOfAgent(at), GrantScopes: deriveInferenceScopes(t.GraderModel)}
		if err = checkFactoryLimit(ctx, s.types.limits, asks, nil); err != nil {
			return err
		}
	}
	if err = s.runs.checkFactoryBudget(ctx, at); err != nil {
		return err
	}
	if t.Cases, err = s.readyCases(ctx, at); err != nil {
		return err
	}
	t.Memories, err = s.runs.memoriesToTry(ctx, at)
	return err
}

// readyCases are the cases of an agent whose folder is kept.
func (s *EvalService) readyCases(ctx context.Context, at AgentType) ([]TrialCase, error) {
	cases, err := s.store.EvalCases(ctx, at.TenantID, at.ID)
	if err != nil {
		return nil, err
	}
	var out []TrialCase
	for _, c := range cases {
		if c.Folder == SealReady {
			out = append(out, TrialCase{ID: c.ID, Name: c.Name, Revision: c.Revision})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: the agent has no case whose folder is ready", ErrInvalidEval)
	}
	return out, nil
}

// Trial returns a comparison with its results.
func (s *EvalService) Trial(ctx context.Context, id string) (*EvalTrial, error) {
	t, err := s.store.EvalTrial(ctx, tenantFromContext(ctx), id)
	if err != nil {
		return nil, err
	}
	if _, err = s.types.GetAgentType(ctx, t.AgentTypeID); err != nil {
		return nil, err
	}
	t.Changes = versionChanges(t.Before, t.After)
	if t.Results, err = s.store.EvalResults(ctx, t.ID); err != nil {
		return nil, err
	}
	t.Reused = map[string]int{}
	for _, c := range t.Cases {
		base, err := s.earlier(ctx, *t, c)
		if err != nil {
			return nil, err
		}
		t.Reused[c.ID] = len(base)
	}
	return t, nil
}

// earlier are the results of the present version that a comparison takes over, those that were fresh when it began.
func (s *EvalService) earlier(ctx context.Context, t EvalTrial, c TrialCase) ([]bool, error) {
	return s.store.EarlierResults(ctx, c.ID, c.Revision, t.BeforeKey, t.ID, t.CreatedAt.Add(-baseResultsFor))
}

// Stop ends a comparison, and nothing is said about the versions. The worker stops the run in progress.
func (s *EvalService) Stop(ctx context.Context, id string) (*EvalTrial, error) {
	t, err := s.store.EvalTrial(ctx, tenantFromContext(ctx), id)
	if err != nil {
		return nil, err
	}
	if _, err = s.writable(ctx, t.AgentTypeID); err != nil {
		return nil, err
	}
	t.State, t.StopReason = TrialStopped, "A person stopped it."
	ended, err := s.store.EndEvalTrial(ctx, *t)
	if err != nil {
		return nil, err
	}
	if !ended {
		return nil, fmt.Errorf("%w: the comparison ended already", ErrEvalConflict)
	}
	return s.Trial(ctx, id)
}

// SetGate sets what happens to a new version that no comparison tried.
func (s *EvalService) SetGate(ctx context.Context, agentTypeID string, gate EvalGate) error {
	at, err := s.writable(ctx, agentTypeID)
	if err != nil {
		return err
	}
	if !slices.Contains(evalGates, gate) {
		return fmt.Errorf("%w: gate must be off, warn or hold", ErrInvalidEval)
	}
	return s.store.SetEvalGate(ctx, at.TenantID, at.ID, gate, callerSubject(ctx))
}

// heldVersion is returned for an edit that the gate of the agent holds back.
type heldVersion struct{ verdict TrialVerdict }

func (e *heldVersion) Error() string {
	switch e.verdict {
	case TrialWorse:
		return "a comparison found this version worse than the one in use; give untried_reason to save it all the same"
	case TrialUnsure:
		return "the comparison of this version could not tell whether it broke something; compare it again on cases that the present version passes, or give untried_reason to save it all the same"
	case TrialNoDifference:
	}
	return "this agent takes no new version before a comparison tried it; compare it first, or give untried_reason to save it all the same"
}

var errHeldNeedsPerson = errors.New("only a person may save a version that the gate holds back")

// checkGate holds back an edit that changes how the agent works when its gate is hold and no comparison of exactly that
// version ended well. A file or a repository is not held: whoever merged it decided there. Neither is a person who
// goes back to a version that the agent worked by before, which is the way out of a bad one.
func (s *AgentTypeService) checkGate(ctx context.Context, before AgentType, after *AgentType, req UpdateAgentTypeRequest) error {
	if _, declared := declaredFromContext(ctx); declared || s.gates == nil || req.restores || versionOfAgent(before) == versionOfAgent(*after) {
		return nil
	}
	gate, err := s.gates.EvalGateOf(ctx, after.ID)
	if err != nil || gate != GateHold {
		return err
	}
	verdict, err := s.gates.VerdictOn(ctx, after.ID, versionOfAgent(*after).key(*after))
	if err != nil || verdict == TrialNoDifference {
		return err
	}
	reason := strings.TrimSpace(req.UntriedReason)
	switch {
	case reason == "":
		return &heldVersion{verdict: verdict}
	case !isPerson(ctx):
		return errHeldNeedsPerson
	case utf8.RuneCountInString(reason) > maxMemoryReason:
		return fmt.Errorf("%w: untried_reason must be %d characters or fewer", ErrInvalidEval, maxMemoryReason)
	}
	after.untriedReason = reason
	return nil
}

// applyThroughGate applies req to at when the gate of the agent lets it through.
func (s *AgentTypeService) applyThroughGate(ctx context.Context, at *AgentType, req UpdateAgentTypeRequest) error {
	before := *at
	if err := s.applyBundleUpdate(ctx, at, req.Bundles); err != nil {
		return err
	}
	applyAgentTypeUpdates(at, req)
	return s.checkGate(ctx, before, at, req)
}

// gateStore is what an edit reads of the evals of an agent, and what the deletion of an agent ends of them.
type gateStore interface {
	GetTrialAgent(ctx context.Context, parentID string) (*AgentType, error)
	EndEvalsOf(ctx context.Context, agentTypeID string) error
	EvalGateOf(ctx context.Context, agentTypeID string) (EvalGate, error)
	VerdictOn(ctx context.Context, agentTypeID, versionKey string) (TrialVerdict, error)
}

var errModelNotYours = errors.New("you may not use this model")

// mayUseModel returns nil when the caller holds the right to use a model that the platform is to call.
func (s *AgentTypeService) mayUseModel(ctx context.Context, model string) error {
	family, name, ok := strings.Cut(model, "/")
	if !ok || s.callers == nil {
		return errModelNotYours
	}
	held, err := s.callers.CallerEffectiveScopes(ctx, callerBearerFromContext(ctx))
	if err != nil {
		return fmt.Errorf("read the caller's scopes: %w", err)
	}
	if len(policy.Uncovered(held, []string{modelUseScope(family, name)})) > 0 {
		return errModelNotYours
	}
	return nil
}

// SetModelGrant installs what sets the tenant's grading grant to the models the platform calls for it.
func (s *AgentTypeService) SetModelGrant(sync func(ctx context.Context, tenantID string) error) {
	s.modelGrant = sync
}

func (s *AgentTypeService) syncModelGrant(ctx context.Context, tenantID string) error {
	if s.modelGrant == nil {
		return nil
	}
	return s.modelGrant(ctx, tenantID)
}

// SetGates makes edits respect the gates of agents, and deletions end their evals.
func (s *AgentTypeService) SetGates(g gateStore) { s.gates = g }

// withReason is at with why it was saved past its gate.
func withReason(at AgentType, reason string) AgentType {
	at.untriedReason = reason
	return at
}
