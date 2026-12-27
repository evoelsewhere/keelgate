package agents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// The runs of a comparison. A trial is a run of a hidden agent that may call its model and reach nothing else. It starts
// in a copy of the folder of its case, with the version of the agent that it tries.

const (
	// evalChainDepth is the depth at which no trigger fires, so what a trial or the preparation of a case causes
	// starts no agent. keelgate-triggers holds the same number as maxChainDepth.
	evalChainDepth = 5
	// maxSealBytes bounds the kept home folder of a case.
	maxSealBytes = 4 << 30
	// caseFolder is where the commands that prepare a case leave its files, under the home folder.
	caseFolder = "case"
)

// AgentVersion is the part of an agent that a comparison may change.
type AgentVersion struct {
	Instructions    string         `json:"instructions"`
	Model           string         `json:"model"`
	ReasoningEffort effort.Level   `json:"reasoning_effort"`
	Framework       AgentFramework `json:"framework"`
}

// versionOfAgent is how the agent works now.
func versionOfAgent(at AgentType) AgentVersion {
	return AgentVersion{Instructions: at.SystemPrompt, Model: at.model(), ReasoningEffort: at.ReasoningEffort, Framework: at.Framework}
}

// key names a version together with what else a trial of it depends on: the agent's skills and its environments.
func (v AgentVersion) key(at AgentType) string {
	data, _ := json.Marshal([]any{v, sortedStrings(at.Bundles), at.Environments})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

// triedRun is what one run of a trial works with.
type triedRun struct {
	Version AgentVersion
	SealKey string
}

// evalRuns tells the runs of comparisons what they are for. *PostgresRepository implements it.
type evalRuns interface {
	TriedRun(ctx context.Context, runID string) (triedRun, error)
	// SealKeyOf is the key under which the folder that the run prepares is kept.
	SealKeyOf(ctx context.Context, runID string) (string, error)
	// SealKept records that it is.
	SealKept(ctx context.Context, runID string) error
	// WorksSince is when the run of a trial got its first message, nil before.
	WorksSince(ctx context.Context, runID string) (*time.Time, error)
	// TrialMemories are the notes that both versions of the run's comparison work with.
	TrialMemories(ctx context.Context, runID string) ([]GivenMemory, error)
}

// SetEvals lets comparisons run.
func (s *RunService) SetEvals(e evalRuns) { s.evals = e }

const trialInstructions = `

# This run has no connection to the outside

Nothing outside of the sandbox can be reached: no website, no repository host and no service. The workspace holds the files
you need. Where your work calls for something outside, such as a comment, a push or a pull request, write what you would have
sent to the folder outbox/ of the workspace, one file for each, and go on as if it was sent.
`

// triedVersion is at with the version that the run of a trial tries.
func (s *RunService) triedVersion(ctx context.Context, at AgentType, run Run) (AgentType, error) {
	if at.TrialOf == "" {
		return at, nil
	}
	if s.evals == nil {
		return at, errors.New("this service runs no comparisons")
	}
	tried, err := s.evals.TriedRun(ctx, run.ID)
	if err != nil {
		return at, err
	}
	v := tried.Version
	at.SystemPrompt, at.ModelID, at.ReasoningEffort, at.Framework = v.Instructions+trialInstructions, &v.Model, v.ReasoningEffort, v.Framework
	return at, nil
}

// memoriesToTry are the notes in use of an agent, which the runs of a comparison that begins now work with. They are chosen
// once, so that both versions get the same. A trial knows no repository, so it has none of the notes of one.
func (s *RunService) memoriesToTry(ctx context.Context, at AgentType) ([]TrialMemory, error) {
	if s.memories == nil {
		return nil, nil
	}
	usable, err := s.memories.UsableMemories(ctx, at.TenantID, at.ID, nil)
	if err != nil {
		return nil, fmt.Errorf("read the memories of the agent: %w", err)
	}
	var out []TrialMemory
	chosen, _ := chooseMemories(usable)
	for _, m := range chosen {
		out = append(out, TrialMemory{ID: m.ID, Version: m.Version, Start: true})
	}
	for _, m := range usable {
		if !slices.ContainsFunc(chosen, func(c Memory) bool { return c.ID == m.ID }) {
			out = append(out, TrialMemory{ID: m.ID, Version: m.Version})
		}
	}
	return out, nil
}

var errSealGone = errors.New("the prepared folder of the case is gone; prepare it again")

// provisionSealed gives the run of a trial a sandbox whose home folder is a copy of the case's. It never starts one
// without: the trial would measure something else.
func (s *RunService) provisionSealed(ctx context.Context, run Run, at AgentType, spec SandboxSpec) (Sandbox, error) {
	if s.setups == nil || s.evals == nil {
		return Sandbox{}, errors.New("this service runs no comparisons")
	}
	tried, err := s.evals.TriedRun(ctx, run.ID)
	if err != nil {
		return Sandbox{}, err
	}
	_, found, err := s.runtime.LookupSandbox(ctx, run.ID, run.TenantID)
	if err != nil {
		return Sandbox{}, fmt.Errorf("look for the run's sandbox: %w", err)
	}
	spec.Setup = &SandboxSetup{Key: tried.SealKey, Restore: !found}
	sandbox, err := s.runtime.ProvisionSandbox(ctx, run, at.Slug, spec)
	if err != nil || found || sandbox.SetupRestored {
		return sandbox, err
	}
	if _, err = s.runtime.DeleteSandbox(ctx, run.ID, run.TenantID); err != nil {
		s.logger.Warn(ctx, "deleting a sandbox without the folder of its case failed", runFields(run, err)...)
	}
	return Sandbox{}, errSealGone
}

// sealCommand prepares the folder of a case. A checkout keeps its files and loses its history, which may hold the change
// that a trial is to find, and with it the address and the credentials of its remote.
func sealCommand(prepare string) string {
	return `mkdir -p "$HOME/` + caseFolder + `" && cd "$HOME/` + caseFolder + `" || exit 97
(
` + prepare + `
) || exit $?
cd "$HOME/` + caseFolder + `" || exit 97
find . -name .git -prune -print | while IFS= read -r git; do
  top=$(dirname "$git")
  rm -rf "$git" || exit 98
  ( cd "$top" && git init -q && git add -A && git -c user.name=case -c user.email=case@example.invalid commit -q --allow-empty -m "The state of the case" ) || exit 98
done || exit 98
`
}

// trialCommand puts the files of the case into the workspace, where every tool of the agent sees them.
const trialCommand = `cp -a "$HOME/` + caseFolder + `/." "$WORKSPACE/" && mkdir -p "$WORKSPACE/outbox"`

// keepSeal keeps the home folder of the run that prepared a case.
func (s *RunService) keepSeal(ctx context.Context, run Run) *checkFailure {
	if s.setups == nil || s.evals == nil {
		return checkFailedWith("This service keeps no folders.", "")
	}
	key, err := s.evals.SealKeyOf(ctx, run.ID)
	if err == nil {
		_, err = s.setups.runtime.SaveSetup(ctx, run.ID, run.TenantID, key, maxSealBytes)
	}
	if err == nil {
		err = s.evals.SealKept(ctx, run.ID)
	}
	if err != nil {
		s.logger.Warn(ctx, "keeping the folder of a case failed", runFields(run, err)...)
		return checkFailedWith("The prepared folder could not be kept: "+err.Error(), "")
	}
	return nil
}

// evalRun is a run that a comparison starts.
type evalRun struct {
	id      string
	agent   AgentType
	message string
	command string
	purpose checkPurpose
	// graderModel is asked about the run when it is done, "" for none.
	graderModel string
}

// evalRunCreator is who starts the runs of evals. The person who began the comparison stands on the comparison: as the
// creator of its runs, each trial would show in that person's own runs.
const evalRunCreator = "evals"

// newEvalRunID is the id of a run that is recorded before it exists.
func newEvalRunID() string { return uuid.NewString() }

// startEvalRun queues a run without a caller: whoever began the comparison was held to the right to change the agent. The limit
// of the factory holds it as any other run.
func (s *RunService) startEvalRun(ctx context.Context, e evalRun) error {
	if s.checks == nil {
		return errors.New("this service runs no commands")
	}
	ctx, span := agentsTracer.Start(observability.WithRun(ctx, e.id), "agents.startEvalRun")
	defer span.End()
	if err := s.checkFactoryLimits(ctx, e.agent, e.graderModel); err != nil {
		return err
	}
	run := Run{
		ID: e.id, TenantID: e.agent.TenantID, AgentTypeID: e.agent.ID, State: RunStatePending, CreatedBy: evalRunCreator,
		IdentityMode: e.agent.IdentityMode.OrDefault(), InitialMessage: e.message, TraceParent: observability.TraceParent(ctx),
		ChainDepth: evalChainDepth,
	}
	run.TraceID = observability.SampledTraceID(run.TraceParent)
	if existing, err := s.createRun(ctx, span, run); err != nil || existing != nil {
		return errors.Join(err, errors.New("the run could not be created"))
	}
	err := s.checks.store.PutRunCheck(ctx, run.ID, storedCheck{
		RunCheck: RunCheck{Command: e.command, TimeoutSeconds: int(maxCheckTimeout.Seconds())}, State: checkWaiting,
		Message: humanMessagePayload{Content: e.message}, Purpose: e.purpose,
	})
	if err == nil {
		err = s.queue.QueueRun(ctx, run.ID, time.Now().UTC())
	}
	if err != nil {
		s.cleanupFailedStart(ctx, run.ID, "")
		return fmt.Errorf("queue the run of a comparison: %w", err)
	}
	return nil
}

// caseCheck is what the check command of a case said.
type caseCheck struct {
	passed bool
	output string
}

// checkTrialRun runs the check command of a case where the run of a trial worked. An error means that it did not say how
// it ended, which is no result.
func (s *RunService) checkTrialRun(ctx context.Context, runID, command string) (caseCheck, error) {
	sandbox, err := s.ProvisionSandbox(ctx, runID, "", false)
	if err != nil {
		return caseCheck{}, fmt.Errorf("reach the sandbox: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, maxCheckTimeout)
	defer cancel()
	code, output, err := ExecRunner{}.Run(ctx, sandbox.Endpoint, sandbox.ExecToken, "cd \"$WORKSPACE\" || exit 97\n"+command)
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return caseCheck{output: strings.TrimSpace(output + "\nThe check did not end within " + maxCheckTimeout.String() + ".")}, nil
	case err != nil:
		return caseCheck{}, fmt.Errorf("run the check: %w", err)
	case code != 0:
		return caseCheck{output: strings.TrimSpace(fmt.Sprintf("%s\nExit code %d.", output, code))}, nil
	}
	return caseCheck{passed: true, output: output}, nil
}

// endTrialRun closes the session of a run that finished its turn, which ends it as completed.
func (s *RunService) endTrialRun(ctx context.Context, run Run) {
	if run.InstanceID == "" || run.State.Terminal() {
		return
	}
	target, err := s.instanceTarget(ctx, run.InstanceID)
	if err != nil || !s.closeSession(ctx, target, run.ID) {
		s.logger.Warn(ctx, "ending the run of a trial failed; its idle timeout ends it", logging.Field{Key: "run_id", Value: run.ID})
	}
}

// EnsureTrialAgent returns the hidden agent that tries versions of parent, with the right to call models and with its
// parent's skills and environments. perRunUSD bounds each of its runs.
func (s *AgentTypeService) EnsureTrialAgent(ctx context.Context, parent AgentType, models []string, perRunUSD float64) (*AgentType, error) {
	scopes := []string{}
	for _, m := range models {
		for _, scope := range deriveInferenceScopes(m) {
			if !slices.Contains(scopes, scope) {
				scopes = append(scopes, scope)
			}
		}
	}
	want := AgentType{
		TenantID: parent.TenantID, TrialOf: parent.ID, Name: "Trial of " + parent.Name, Slug: "trial-" + strings.ReplaceAll(parent.ID, "-", "")[:20],
		Description: "Tries versions of " + parent.Name + ".", Framework: parent.Framework, IdentityMode: IdentityModeAutonomous,
		GrantScopes: scopes, Connectivity: Connectivity{Mode: ConnectivityNone}, Connectors: []Connector{}, MCPTools: []string{},
		Environments: parent.Environments, Bundles: parent.Bundles, RepositoryContent: new(false), Guardrails: parent.Guardrails,
		MaxConcurrentRuns: 1, IdleTimeoutSecs: int((2 * maxCheckTimeout).Seconds()), ModelID: parent.ModelID, RunModelChoice: RunModelChoice("").OrDefault(),
		Budget: &AgentBudget{PerRunLimitUSD: perRunUSD}, State: AgentTypeStateProvisioning, CreatedBy: creatorSubject(ctx),
	}
	if err := s.authz.checkAgentWriteIn(ctx, IdentityModeAutonomous, parent.FactoryID); err != nil {
		return nil, err
	}
	// The hidden agent is in no factory of its own. The limit of its parent's bounds the models it tries.
	limited := want
	limited.FactoryID = factoryOfAgent(parent)
	if err := s.checkCeiling(ctx, limited, s.scopeResolver()); err != nil {
		return nil, err
	}
	have, err := s.repo.GetAgentTypeBySlug(ctx, want.TenantID, want.Slug)
	switch {
	case errors.Is(err, ErrNotFound):
		want.ID = uuid.NewString()
		if err = s.repo.CreateAgentType(ctx, want); err != nil {
			return nil, fmt.Errorf("create the trial agent: %w", err)
		}
		go s.provisionAgentTypeAsync(context.WithoutCancel(ctx), want)
		return &want, nil
	case err != nil:
		return nil, fmt.Errorf("read the trial agent: %w", err)
	}
	want.ID, want.State, want.CreatedBy, want.CreatedAt, want.ActivatedAt = have.ID, have.State, have.CreatedBy, have.CreatedAt, have.ActivatedAt
	want.Source = have.Source
	err = s.repo.WithGrantLock(ctx, have.ID, func(ctx context.Context) error {
		if grantErr := s.runtime.EnsureAgentGrant(ctx, want); grantErr != nil {
			return fmt.Errorf("%w: %w", ErrGrantNotWritten, grantErr)
		}
		return s.repo.UpdateAgentType(ctx, want)
	})
	if err != nil {
		return nil, fmt.Errorf("update the trial agent: %w", err)
	}
	return &want, nil
}
