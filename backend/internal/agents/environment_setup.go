package agents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/canary"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/quantity"
)

// The setup script of an environment. It runs in the
// run's own sandbox, with that sandbox's network and credentials, before the session learns the sandbox's token. When
// it ends with 0 the home folder is kept, and the next sandbox with the same key starts from a copy.

const (
	// setupUseFor is how long a kept home folder is used, and setupKeepUnused how long one nobody uses stays.
	setupUseFor     = 7 * 24 * time.Hour
	setupKeepUnused = 14 * 24 * time.Hour
	setupTimeout    = 10 * time.Minute
	// setupFlowTimeout bounds a whole provision with a script: the wait for another run's script, the sandbox, the
	// script and a replacement. It outlives the request that started it.
	setupFlowTimeout = 30 * time.Minute
	// setupOutputBytes is how much of the end of a script's output is kept.
	setupOutputBytes = 4 << 10
	// setupMaxSize bounds a kept home folder, below the disk of the environment.
	setupMaxSize = 10 << 30
	// setupEgressWait bounds the wait for the proxy to know a new sandbox, as the session-manager waits.
	setupEgressWait = 90 * time.Second
	setupSweepEvery = time.Hour
	// patiencePoll is how often a request whose patience is over looks whether software or a script takes the time.
	patiencePoll = time.Second
)

// eventSandboxSetup records what a run's sandbox got of the setup script.
const eventSandboxSetup = "sandbox_setup"

// SetupStatus is the outcome of a setup script.
type SetupStatus string

// Outcomes of a setup script. Only a ready result is used again.
const (
	SetupRunning SetupStatus = "running"
	SetupReady   SetupStatus = "ready"
	SetupFailed  SetupStatus = "failed"
	// SetupUnsaved is a script that ended with 0 whose home folder could not be kept.
	SetupUnsaved SetupStatus = "unsaved"
)

// SetupResult is the last outcome of one key.
type SetupResult struct {
	TenantID      string
	Key           string
	EnvironmentID string
	AgentTypeID   string
	// RunID is the run that ran the script.
	RunID string
	// Delegated reports a script that ran with a person's access, whose output others do not see.
	Delegated bool
	Status    SetupStatus
	ExitCode  int
	Output    string
	Duration  time.Duration
	Size      int64
	RanAt     time.Time
	UsedAt    time.Time
}

func (r SetupResult) usable(now time.Time) bool {
	return r.Status == SetupReady && now.Sub(r.RanAt) < setupUseFor
}

// runSetup is what a run's current sandbox got of the script. A running one that nobody works on was cut short.
type runSetup struct {
	RunID       string
	TenantID    string
	ContainerID string
	Running     bool
	// Note is what the agent is told.
	Note string
}

// setupStore is the storage of setups.
type setupStore interface {
	SetupResult(ctx context.Context, tenantID, key string) (SetupResult, bool, error)
	StartSetup(ctx context.Context, r SetupResult) error
	// FinishSetup writes the outcome and reports false when the result was cleared meanwhile.
	FinishSetup(ctx context.Context, r SetupResult) (bool, error)
	TouchSetup(ctx context.Context, tenantID, key string, at time.Time) error
	DeleteSetup(ctx context.Context, tenantID, key string) error
	// DeleteAgentSetups forgets the outcomes of an agent and returns their keys.
	DeleteAgentSetups(ctx context.Context, tenantID, agentTypeID string) ([]string, error)
	// UnusedSetups are the outcomes not used since before, and those whose agent or environment is gone.
	UnusedSetups(ctx context.Context, before time.Time) ([]SetupResult, error)
	AllSetupKeys(ctx context.Context) ([]string, error)
	RunSetup(ctx context.Context, runID string) (runSetup, error)
	PutRunSetup(ctx context.Context, s runSetup) error
	PruneSetupRecords(ctx context.Context, before time.Time) error
}

// setupRuntime is what a setup asks of the runtime.
type setupRuntime interface {
	SaveSetup(ctx context.Context, runID, tenantID, key string, maxBytes int64) (int64, error)
	RemoveSetup(ctx context.Context, key string) error
	SetupKeys(ctx context.Context) ([]string, error)
}

// scriptRunner runs a command in a sandbox through sandbox-exec, and returns its exit code and the end of its output.
type scriptRunner interface {
	Run(ctx context.Context, endpoint, token, command string) (int, string, error)
}

type setups struct {
	store   setupStore
	runtime setupRuntime
	exec    scriptRunner
	// runs serializes the provisions of one run, and keys the script of one key.
	runs, keys slots
	now        func() time.Time
	timeout    time.Duration
	egressWait time.Duration
	egressPoll time.Duration

	mu    sync.Mutex
	swept time.Time
	// preparing holds the runs whose sandbox is being provisioned with software or a setup script.
	preparing map[string]bool
}

// errSandboxPreparing reports a provision whose downloads, services or setup script outlast the patience of the request.
// The work goes on.
var errSandboxPreparing = errors.New("the sandbox is still being prepared")

// prepare marks the run as being prepared until the returned function is called.
func (p *setups) prepare(runID string) (done func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.preparing == nil {
		p.preparing = map[string]bool{}
	}
	p.preparing[runID] = true
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.preparing, runID)
	}
}

// after closes late once patience is over and the run is being prepared. The returned function ends the wait.
func (p *setups) after(patience time.Duration, runID string, late chan struct{}) (stop func()) {
	ended := make(chan struct{})
	go func() {
		wait := time.NewTimer(patience)
		defer wait.Stop()
		for {
			select {
			case <-ended:
				return
			case <-wait.C:
			}
			if p.isPreparing(runID) {
				close(late)
				return
			}
			// Something else takes the time. The software and the script may come after it.
			wait.Reset(patiencePoll)
		}
	}()
	return func() { close(ended) }
}

// runTurn waits until no other provision of the run works, and returns how to let the next one in.
func (s *RunService) runTurn(ctx context.Context, runID string, late <-chan struct{}) (release func(), err error) {
	turnCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-late:
			cancel()
		case <-turnCtx.Done():
		}
	}()
	release, _, err = s.setups.runs.acquire(turnCtx, runID)
	if err == nil {
		return release, nil
	}
	if ctx.Err() == nil {
		return nil, errSandboxPreparing
	}
	return nil, fmt.Errorf("wait for the run's other provision: %w", err)
}

func (p *setups) isPreparing(runID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.preparing[runID]
}

// SetSetups makes environments with a setup script run it. Without it the script is not run.
func (s *RunService) SetSetups(store setupStore, runtime setupRuntime, exec scriptRunner) {
	s.setups = &setups{
		store: store, runtime: runtime, exec: exec, now: time.Now,
		timeout: setupTimeout, egressWait: setupEgressWait, egressPoll: 2 * time.Second,
	}
}

// slots is a lock per key whose wait ends with the context.
type slots struct {
	mu sync.Mutex
	m  map[string]*slot
}

type slot struct {
	held  chan struct{}
	users int
}

// acquire returns how to release the key, and whether it had to wait for it.
func (s *slots) acquire(ctx context.Context, key string) (release func(), waited bool, err error) {
	s.mu.Lock()
	if s.m == nil {
		s.m = map[string]*slot{}
	}
	l := s.m[key]
	if l == nil {
		l = &slot{held: make(chan struct{}, 1)}
		s.m[key] = l
	}
	l.users++
	s.mu.Unlock()
	leave := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if l.users--; l.users == 0 {
			delete(s.m, key)
		}
	}
	select {
	case l.held <- struct{}{}:
	default:
		waited = true
		select {
		case l.held <- struct{}{}:
		case <-ctx.Done():
			leave()
			return nil, true, ctx.Err()
		}
	}
	return func() { <-l.held; leave() }, waited, nil
}

// setupKey names the results that may stand in for each other: the same agent, with the same access, running the same
// script in the same software. A delegated agent's script reaches what its starter reaches, so its key holds the
// starter too. The model of the agent is no part of its access.
func setupKey(run Run, at AgentType, spec SandboxSpec) string {
	type version struct{ Name, Version string }
	var chosen []version
	for _, c := range spec.Software.Selection() {
		chosen = append(chosen, version{c.Name, c.Version})
	}
	delegator := ""
	if at.IsDelegated() {
		delegator = run.CreatedBy
	}
	grants := slices.Sorted(maps.Keys(stringSet(at.GrantScopes)))
	grants = slices.DeleteFunc(grants, func(s string) bool { return strings.HasPrefix(s, "inference:") })
	// Marshaling these types cannot fail.
	data, _ := json.Marshal([]any{
		run.TenantID, at.ID, spec.EnvironmentID, spec.SetupScript, spec.Image, chosen, spec.Variables,
		spec.Access, at.Connectors, at.Connectivity, at.MCPTools, delegator, grants,
	})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

// provisionPrepared provisions the run's sandbox, with the setup script of its environment when it has one. The
// caller holds the run's slot.
func (s *RunService) provisionPrepared(ctx context.Context, run Run, at AgentType, spec SandboxSpec) (Sandbox, error) {
	script := strings.TrimSpace(spec.SetupScript) != ""
	if s.setups != nil && (script || !spec.Software.Empty()) {
		defer s.setups.prepare(run.ID)()
	}
	if s.setups == nil || !script {
		return s.runtime.ProvisionSandbox(ctx, run, at.Slug, spec)
	}
	p := s.setups
	key := setupKey(run, at, spec)
	spec.Setup = &SandboxSetup{Key: key}

	sandbox, done, err := s.startInCurrent(ctx, run, at, spec)
	if err != nil || done {
		return sandbox, err
	}
	sandbox, done, err = s.startFromStored(ctx, run, at, spec)
	if err != nil || done {
		return sandbox, err
	}

	// One run at a time runs the script of a key. The others wait and start from its result. When it failed they go
	// without, so that a script that always fails does not queue every run behind it.
	waitFrom := p.now()
	release, waited, err := p.keys.acquire(ctx, run.TenantID+"/"+key)
	if err != nil {
		return Sandbox{}, fmt.Errorf("wait for the setup script of another run: %w", err)
	}
	defer release()
	if waited {
		// The other script can take long enough for the run to end.
		if s.runEnded(ctx, run) {
			return Sandbox{}, fmt.Errorf("%w: the run ended", ErrNotFound)
		}
		sandbox, done, err = s.startAfterAnother(ctx, run, at, spec, waitFrom)
		if err != nil || done {
			return sandbox, err
		}
	}
	return s.runScript(ctx, run, at, spec)
}

// startInCurrent keeps the run's live sandbox when it was prepared or has nothing to prepare, and reports whether it
// did. One whose script was cut short, or never ran, is deleted.
func (s *RunService) startInCurrent(ctx context.Context, run Run, at AgentType, spec SandboxSpec) (Sandbox, bool, error) {
	current, found, err := s.runtime.LookupSandbox(ctx, run.ID, run.TenantID)
	// A sandbox that cannot be used is replaced by the provision. One that the engine cannot name now may be in use, and
	// going on would take it for one that was not prepared.
	if err != nil && !errors.Is(err, errSandboxUnusable) {
		return Sandbox{}, false, fmt.Errorf("look for the run's sandbox: %w", err)
	}
	if err != nil || !found {
		return Sandbox{}, false, nil
	}
	record, err := s.setups.store.RunSetup(ctx, run.ID)
	if err != nil {
		return Sandbox{}, false, fmt.Errorf("read the run's setup: %w", err)
	}
	done := record.ContainerID == current.ID && !record.Running
	if current.SetupKey == "" || done {
		sandbox, provisionErr := s.runtime.ProvisionSandbox(ctx, run, at.Slug, spec)
		if provisionErr == nil && done && record.ContainerID == sandbox.ID {
			addNote(&sandbox, record.Note)
		}
		return sandbox, true, provisionErr
	}
	if _, err = s.runtime.DeleteSandbox(ctx, run.ID, run.TenantID); err != nil {
		return Sandbox{}, false, fmt.Errorf("delete the unprepared sandbox: %w", err)
	}
	return Sandbox{}, false, nil
}

// startFromStored starts from the kept result of the key when there is a usable one, and reports whether it did.
func (s *RunService) startFromStored(ctx context.Context, run Run, at AgentType, spec SandboxSpec) (Sandbox, bool, error) {
	p := s.setups
	result, ok, err := p.store.SetupResult(ctx, run.TenantID, spec.Setup.Key)
	if err != nil {
		return Sandbox{}, false, fmt.Errorf("read the setup result: %w", err)
	}
	if !ok || !result.usable(p.now()) {
		return Sandbox{}, false, nil
	}
	sandbox, restored, err := s.startFromResult(ctx, run, at, spec, result)
	if err != nil || restored {
		return sandbox, true, err
	}
	// The volume is gone, so the script runs again, in a new sandbox.
	if _, err = s.runtime.DeleteSandbox(ctx, run.ID, run.TenantID); err != nil {
		return Sandbox{}, false, fmt.Errorf("delete the unprepared sandbox: %w", err)
	}
	if err = p.store.DeleteSetup(ctx, run.TenantID, spec.Setup.Key); err != nil {
		return Sandbox{}, false, fmt.Errorf("forget the setup result: %w", err)
	}
	return Sandbox{}, false, nil
}

// startAfterAnother uses what the run that was waited for left: its result, or its failure, and reports whether it did.
func (s *RunService) startAfterAnother(ctx context.Context, run Run, at AgentType, spec SandboxSpec, waitFrom time.Time) (Sandbox, bool, error) {
	p := s.setups
	result, ok, err := p.store.SetupResult(ctx, run.TenantID, spec.Setup.Key)
	switch {
	case err != nil:
		return Sandbox{}, false, fmt.Errorf("read the setup result: %w", err)
	case ok && result.usable(p.now()):
		sandbox, restored, err := s.startFromResult(ctx, run, at, spec, result)
		return sandbox, err != nil || restored, err
	case ok && result.Status == SetupFailed && !result.RanAt.Before(waitFrom.Add(-setupTimeout)):
		sandbox, err := s.startWithout(ctx, run, at, spec, result)
		return sandbox, true, err
	}
	return Sandbox{}, false, nil
}

// startFromResult provisions a sandbox whose home folder starts as the kept one, and reports whether it did.
func (s *RunService) startFromResult(ctx context.Context, run Run, at AgentType, spec SandboxSpec, result SetupResult) (Sandbox, bool, error) {
	spec.Setup = &SandboxSetup{Key: spec.Setup.Key, Restore: true}
	sandbox, err := s.runtime.ProvisionSandbox(ctx, run, at.Slug, spec)
	if err != nil || !sandbox.SetupRestored {
		return sandbox, false, err
	}
	note := restoredNote(result.RanAt)
	if err = s.setups.store.TouchSetup(ctx, run.TenantID, result.Key, s.setups.now()); err != nil {
		s.logger.Warn(ctx, "recording the use of a setup failed", runFields(run, err)...)
	}
	if err = s.setups.store.PutRunSetup(ctx, runSetup{RunID: run.ID, TenantID: run.TenantID, ContainerID: sandbox.ID, Note: note}); err != nil {
		return Sandbox{}, false, fmt.Errorf("record the run's setup: %w", err)
	}
	s.recordSetup(ctx, run.ID, spec, "restored", result)
	addNote(&sandbox, note)
	return sandbox, true, nil
}

// startWithout provisions a sandbox for a run whose script failed just now.
func (s *RunService) startWithout(ctx context.Context, run Run, at AgentType, spec SandboxSpec, failed SetupResult) (Sandbox, error) {
	sandbox, err := s.runtime.ProvisionSandbox(ctx, run, at.Slug, spec)
	if err != nil {
		return Sandbox{}, err
	}
	note := failedNote(failed, s.setups.timeout)
	if err = s.setups.store.PutRunSetup(ctx, runSetup{RunID: run.ID, TenantID: run.TenantID, ContainerID: sandbox.ID, Note: note}); err != nil {
		return Sandbox{}, fmt.Errorf("record the run's setup: %w", err)
	}
	s.recordSetup(ctx, run.ID, spec, string(SetupFailed), failed)
	addNote(&sandbox, note)
	return sandbox, nil
}

// runScript provisions a sandbox, runs the script in it and keeps the result. The caller holds the key's slot.
func (s *RunService) runScript(ctx context.Context, run Run, at AgentType, spec SandboxSpec) (Sandbox, error) {
	p := s.setups
	result := SetupResult{
		TenantID: run.TenantID, Key: spec.Setup.Key, EnvironmentID: spec.EnvironmentID, AgentTypeID: at.ID, RunID: run.ID,
		Delegated: at.IsDelegated(), Status: SetupRunning, RanAt: p.now(), UsedAt: p.now(),
	}
	sandbox, err := s.runtime.ProvisionSandbox(ctx, run, at.Slug, spec)
	if err != nil {
		return Sandbox{}, err
	}
	record := runSetup{RunID: run.ID, TenantID: run.TenantID, ContainerID: sandbox.ID, Running: true}
	if err = p.store.PutRunSetup(ctx, record); err != nil {
		return Sandbox{}, fmt.Errorf("record the run's setup: %w", err)
	}
	if err = p.store.StartSetup(ctx, result); err != nil {
		return Sandbox{}, fmt.Errorf("record the setup: %w", err)
	}

	s.executeScript(ctx, run, at, sandbox, spec, &result)

	// A run that ended while the script ran has no use for a sandbox.
	if s.runEnded(ctx, run) {
		s.dropEndedSetup(ctx, run, result)
		return Sandbox{}, fmt.Errorf("%w: the run ended", ErrNotFound)
	}
	s.keepHome(ctx, run, spec, &result)
	kept, err := p.store.FinishSetup(ctx, result)
	if err != nil {
		return Sandbox{}, fmt.Errorf("record the setup: %w", err)
	}
	if !kept {
		// A person cleared it while the script ran.
		if err = p.runtime.RemoveSetup(ctx, result.Key); err != nil {
			s.logger.Warn(ctx, "removing a cleared setup failed", runFields(run, err)...)
		}
	}

	record.Running, record.Note = false, ranNote
	if result.Status == SetupFailed {
		// The agent starts without anything the script left behind, processes included.
		if _, err = s.runtime.DeleteSandbox(ctx, run.ID, run.TenantID); err != nil {
			return Sandbox{}, fmt.Errorf("delete the sandbox of a failed setup: %w", err)
		}
		if sandbox, err = s.runtime.ProvisionSandbox(ctx, run, at.Slug, spec); err != nil {
			return Sandbox{}, err
		}
		record.ContainerID, record.Note = sandbox.ID, failedNote(result, p.timeout)
	}
	if err = p.store.PutRunSetup(ctx, record); err != nil {
		return Sandbox{}, fmt.Errorf("record the run's setup: %w", err)
	}
	s.recordSetup(ctx, run.ID, spec, string(result.Status), result)
	addNote(&sandbox, record.Note)
	return sandbox, nil
}

// executeScript runs the script in the sandbox and writes how it went into result.
func (s *RunService) executeScript(ctx context.Context, run Run, at AgentType, sandbox Sandbox, spec SandboxSpec, result *SetupResult) {
	p := s.setups
	s.awaitSetupEgress(ctx, at, sandbox)
	// Before the deadline is set, so a script that reaches it has lasted at least the timeout.
	started := p.now()
	scriptCtx, cancel := context.WithTimeout(ctx, p.timeout)
	code, output, execErr := p.exec.Run(scriptCtx, sandbox.Endpoint, sandbox.ExecToken, "cd \"$HOME\" || exit 97\n"+spec.SetupScript)
	timedOut := errors.Is(scriptCtx.Err(), context.DeadlineExceeded)
	cancel()
	result.Duration, result.ExitCode, result.Output = p.now().Sub(started), code, output
	switch {
	case timedOut:
		result.Status, result.ExitCode = SetupFailed, -1
	case execErr != nil:
		s.logger.Warn(ctx, "running a setup script failed", runFields(run, execErr)...)
		result.Status, result.ExitCode = SetupFailed, -1
		result.Output = strings.TrimSpace(output + "\nThe sandbox stopped answering while the script ran.")
	case code != 0:
		result.Status = SetupFailed
	default:
		result.Status = SetupReady
	}
}

// runEnded reports a run that needs no sandbox any more, or cannot be read.
func (s *RunService) runEnded(ctx context.Context, run Run) bool {
	now, err := s.repo.GetRun(ctx, run.ID)
	return err != nil || now.State.Terminal() || now.DeletedAt != nil
}

// dropEndedSetup removes the sandbox of a run that ended and records that nothing was kept.
func (s *RunService) dropEndedSetup(ctx context.Context, run Run, result SetupResult) {
	if _, err := s.runtime.DeleteSandbox(ctx, run.ID, run.TenantID); err != nil {
		s.logger.Warn(ctx, "Sandbox container deletion failed", runFields(run, err)...)
	}
	result.Status, result.Output = SetupUnsaved, "The run ended while the script ran."
	if _, err := s.setups.store.FinishSetup(ctx, result); err != nil {
		s.logger.Warn(ctx, "recording a setup failed", runFields(run, err)...)
	}
}

// keepHome keeps the home folder of a script that ended well.
func (s *RunService) keepHome(ctx context.Context, run Run, spec SandboxSpec, result *SetupResult) {
	if result.Status != SetupReady {
		return
	}
	limit := int64(setupMaxSize)
	if disk, err := quantity.Parse(spec.Size.Disk); err == nil {
		limit = min(limit, disk)
	}
	size, err := s.setups.runtime.SaveSetup(ctx, run.ID, run.TenantID, result.Key, limit)
	result.Size = size
	if err != nil {
		s.logger.Warn(ctx, "keeping a prepared home folder failed", runFields(run, err)...)
		result.Status, result.Output = SetupUnsaved, "The home folder could not be kept: "+err.Error()
	}
}

// awaitSetupEgress waits until the proxy attributes the new sandbox, so that the script's first call out does not
// fail. An agent with no host to probe is not waited for.
func (s *RunService) awaitSetupEgress(ctx context.Context, at AgentType, sandbox Sandbox) {
	command, ok := canary.Command(s.egressCanaryHost(ctx, at))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, s.setups.egressWait)
	defer cancel()
	for {
		if code, _, err := s.setups.exec.Run(ctx, sandbox.Endpoint, sandbox.ExecToken, command); err == nil && code == 0 {
			return
		}
		select {
		case <-ctx.Done():
			s.logger.Warn(ctx, "the egress check before a setup script did not pass in time")
			return
		case <-time.After(s.setups.egressPoll):
		}
	}
}

// recordSetup appends the event that shows on the run what its sandbox got of the script.
func (s *RunService) recordSetup(ctx context.Context, runID string, spec SandboxSpec, status string, result SetupResult) {
	payload := map[string]any{
		"environment": spec.Environment, "status": status, "exit_code": result.ExitCode,
		"duration_seconds": int(result.Duration.Seconds()), "ran_at": result.RanAt.UTC().Format(time.RFC3339),
	}
	if status == string(SetupFailed) || status == string(SetupUnsaved) {
		payload["output"] = result.Output
	}
	data, _ := json.Marshal(payload)
	at := eventTime()
	defer s.pubsub.LockRun(runID)()
	seqNo, err := s.repo.AppendRunEvent(ctx, RunEvent{RunID: runID, EventType: eventSandboxSetup, Payload: data, CreatedAt: at})
	if err != nil {
		s.logger.Warn(ctx, "persisting the sandbox_setup event failed",
			logging.Field{Key: "run_id", Value: runID}, logging.Field{Key: "error", Value: err.Error()})
		seqNo = 0
	}
	s.pubsub.Publish(runID, PushedEvent{Type: eventSandboxSetup, Payload: data, SequenceNo: seqNo, At: at})
}

func runFields(run Run, err error) []logging.Field {
	return []logging.Field{{Key: "run_id", Value: run.ID}, {Key: "tenant_id", Value: run.TenantID}, {Key: "error", Value: err.Error()}}
}

// setupHint says where the prepared files are: the agent's file tools see only the workspace.
const setupHint = " Its files are on this sandbox's disk, which your file tools cannot see: copy what you want to edit into the workspace, such as `cp -a ~/<folder> \"$WORKSPACE\"/`."

const ranNote = "## Setup script\nThe environment's setup script has run and prepared your home folder `~`." + setupHint

func restoredNote(ranAt time.Time) string {
	return "## Setup script\nYour home folder `~` starts as a copy of what the environment's setup script prepared on " +
		ranAt.UTC().Format(time.DateOnly) + "." + setupHint
}

func failedNote(r SetupResult, timeout time.Duration) string {
	how := fmt.Sprintf("ended with exit code %d", r.ExitCode)
	switch {
	case r.ExitCode >= 0:
	case r.Duration >= timeout:
		how = fmt.Sprintf("did not end within %d minutes", int(timeout.Minutes()))
	default:
		how = "was cut short"
	}
	note := "## Setup script: failed\nThe environment's setup script " + how +
		", so this sandbox has none of its result. Do what you need of it yourself."
	// A delegated agent's result is keyed by the person who started the run, so this is output of their own access.
	if r.Output != "" {
		note += " The end of its output:\n```\n" + r.Output + "\n```"
	}
	return note
}

// addNote appends what the agent is told about the setup to what it is told about the sandbox.
func addNote(sandbox *Sandbox, note string) {
	if note == "" {
		return
	}
	sandbox.Software = strings.TrimSpace(sandbox.Software + "\n\n" + note)
}

// setupDone reports whether the session may learn about a sandbox: one made for a script is kept back until the
// script ended in it.
func (s *RunService) setupDone(ctx context.Context, runID string, sandbox Sandbox) (bool, error) {
	if s.setups == nil || sandbox.SetupKey == "" {
		return true, nil
	}
	record, err := s.setups.store.RunSetup(ctx, runID)
	if err != nil {
		return false, fmt.Errorf("read the run's setup: %w", err)
	}
	return record.ContainerID == sandbox.ID && !record.Running, nil
}

// RemoveAgentSetups removes what the setup scripts of a deleted agent kept. A script that still runs finds its record
// gone and keeps nothing. The sweep removes what stays behind here.
func (s *RunService) RemoveAgentSetups(ctx context.Context, tenantID, agentTypeID string) error {
	if s.setups == nil {
		return nil
	}
	keys, err := s.setups.store.DeleteAgentSetups(ctx, tenantID, agentTypeID)
	if err != nil {
		return err
	}
	var errs []error
	for _, key := range keys {
		errs = append(errs, s.setups.runtime.RemoveSetup(ctx, key))
	}
	return errors.Join(errs...)
}

// sweepSetups removes the results nobody used for 14 days or nobody can use any more, the volumes without a result, and
// old records.
func (s *RunService) sweepSetups(ctx context.Context) {
	p := s.setups
	if p == nil {
		return
	}
	p.mu.Lock()
	due := p.now().Sub(p.swept) >= setupSweepEvery
	if due {
		p.swept = p.now()
	}
	p.mu.Unlock()
	if !due {
		return
	}
	if err := p.sweep(ctx); err != nil {
		s.logger.Error(ctx, "sweeping the setup results failed", logging.Field{Key: "error", Value: err.Error()})
	}
}

func (p *setups) sweep(ctx context.Context) error {
	unused, err := p.store.UnusedSetups(ctx, p.now().Add(-setupKeepUnused))
	if err != nil {
		return fmt.Errorf("list unused setups: %w", err)
	}
	var errs []error
	for _, r := range unused {
		if err = p.runtime.RemoveSetup(ctx, r.Key); err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, p.store.DeleteSetup(ctx, r.TenantID, r.Key))
	}
	// The volumes are listed first: a result is recorded before its volume is made.
	volumes, err := p.runtime.SetupKeys(ctx)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	recorded, err := p.store.AllSetupKeys(ctx)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	known := make(map[string]bool, len(recorded))
	for _, key := range recorded {
		known[key] = true
	}
	for _, key := range volumes {
		if !known[key] {
			errs = append(errs, p.runtime.RemoveSetup(ctx, key))
		}
	}
	errs = append(errs, p.store.PruneSetupRecords(ctx, p.now().Add(-usageKeptFor)))
	return errors.Join(errs...)
}
