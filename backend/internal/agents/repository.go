package agents

import (
	"context"
	"encoding/json"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
)

// AgentTypeRepository is the persistence interface for agent type operations.
type AgentTypeRepository interface {
	CreateAgentType(ctx context.Context, at AgentType) error
	// GetAgentType, GetAgentTypeBySlug, ListAgentTypes and ListAgentTypesByEnvironment leave out deleted agent types.
	GetAgentType(ctx context.Context, id string) (*AgentType, error)
	// GetAgentTypeWithDeleted and ListAgentTypesWithDeleted include deleted agent types. Run reads use them.
	GetAgentTypeWithDeleted(ctx context.Context, id string) (*AgentType, error)
	ListAgentTypesWithDeleted(ctx context.Context, tenantID string) ([]AgentType, error)
	GetAgentTypeBySlug(ctx context.Context, tenantID, slug string) (*AgentType, error)
	ListAgentTypes(ctx context.Context, tenantID string) ([]AgentType, error)
	// ListAllAgentTypeSlugs returns the distinct set of live agent type slugs across all tenants.
	// Used by scope registration to build the per-agent-type vocabulary.
	ListAllAgentTypeSlugs(ctx context.Context) ([]string, error)
	// ListAgentTypesByEnvironment returns the agent types in a tenant that an
	// environment is attached to. An edit to the environment recompiles their grants.
	ListAgentTypesByEnvironment(ctx context.Context, tenantID, environmentID string) ([]AgentType, error)
	UpdateAgentType(ctx context.Context, at AgentType) error
	// SetAgentTypeState does a compare-and-swap: only updates if current state matches from.
	SetAgentTypeState(ctx context.Context, id string, from, to AgentTypeState) error
	// DeleteAgentType removes the row of an agent type whose first provisioning failed.
	DeleteAgentType(ctx context.Context, id string) error
	// SoftDeleteAgentType removes the agent's environment links and marks it deleted.
	SoftDeleteAgentType(ctx context.Context, id string) error
	// WithAgentLock runs fn holding the agent's lock, which placement and the scaler take before a bind.
	// Calls made with fn's ctx join its transaction.
	WithAgentLock(ctx context.Context, agentTypeID string, fn func(ctx context.Context) error) error
	grantLocker
}

// RunRepository is the persistence interface for run operations, events, and messages.
type RunRepository interface {
	// CreateRun inserts a pending run. When the run carries a trigger and delivery id
	// and a run with the same (tenant, trigger, delivery) exists, it inserts nothing
	// and reports inserted=false. The same goes for a run with RerunOf while another run with the same one is open.
	// A run with sources is linked, and a failed link is returned as linkErr with the run still created.
	CreateRun(ctx context.Context, r Run) (inserted bool, linkErr error, err error)
	// GetRunByDelivery returns the run of the agent type started for a trigger delivery, or ErrNotFound. attempt is 1
	// for the first run, and 2 for the one that runs it again.
	GetRunByDelivery(ctx context.Context, tenantID, triggerID, deliveryID, agentTypeID string, attempt int) (*Run, error)
	// OpenRerun returns the open run that runs the run again, or ErrNotFound.
	OpenRerun(ctx context.Context, tenantID, runID string) (*Run, error)
	// FirstMessage returns what the run was started with.
	FirstMessage(ctx context.Context, runID string) (firstMessage, error)
	// HasLaterMessage reports whether the run was sent a message after its first.
	HasLaterMessage(ctx context.Context, runID string) (bool, error)
	GetRun(ctx context.Context, id string) (*Run, error)
	// ListRuns returns up to q.Limit runs in q.Scope, newest first, after q.After.
	ListRuns(ctx context.Context, tenantID string, q RunListQuery) ([]Run, error)
	// RunUsageTotals returns the inference totals of the given runs in one
	// query, keyed by run id. A run with no usage rows is absent from the map.
	RunUsageTotals(ctx context.Context, tenantID string, runIDs []string) (map[string]RunUsage, error)
	// ReadSkillUsage restricts totals and breakdowns to the tenant and scope.
	// History filters and paging apply only to the matching runs.
	ReadSkillUsage(ctx context.Context, tenantID string, scope RunScope, q SkillUsageQuery) (SkillUsage, error)
	// CountRunOutcomes counts the completed and failed runs in scope that
	// finished in [from, to).
	CountRunOutcomes(ctx context.Context, tenantID string, scope RunScope, from, to time.Time) (RunOutcomes, error)
	// RunStats returns the run counts and durations of the runs in scope for
	// [from, to): runs created in the window are counted by trigger, runs
	// finished in it by outcome and duration, and every run by current state.
	RunStats(ctx context.Context, tenantID string, scope RunScope, from, to time.Time) (RunStats, error)
	// RunActivity counts the runs in scope that ended in the window, by bucket and by agent.
	RunActivity(ctx context.Context, tenantID string, scope RunScope, w usagewindow.Window) (RunActivity, error)
	// RunFailures groups the newest runs in scope that failed or stopped at a budget in [from, to) by why.
	RunFailures(ctx context.Context, tenantID string, scope RunScope, from, to time.Time) (RunFailures, error)
	// SetRunState does a compare-and-swap on runs.state.
	SetRunState(ctx context.Context, id string, from, to RunState) error
	// RunLine reads the tenant's queued runs in line, and what holds the host's memory.
	RunLine(ctx context.Context, tenantID string) (line, error)
	// MoveRunToFront moves a queued run to the front of the tenant's line, and reports whether it passed another run.
	MoveRunToFront(ctx context.Context, tenantID, runID string) (bool, error)
	// AssignInstance sets instance_id and transitions pending→starting atomically,
	// only while the run is still held under the claim taken at claimedAt.
	AssignInstance(ctx context.Context, runID string, claimedAt time.Time, instanceID string) error
	// MarkRunFailed transitions a run that has not ended to the failed terminal state
	// and stamps completed_at. Used to clean up synchronously when a run's start
	// fails after the row was created, so it never lingers in pending/starting
	// waiting for the stale-run reaper.
	MarkRunFailed(ctx context.Context, id string) error
	// ReleaseRunDelivery clears the delivery id of a run whose start failed, so a retry
	// of the same delivery can start a new run instead of resolving to the failed one.
	ReleaseRunDelivery(ctx context.Context, id string) error
	// DiscardUnqueuedRun fails a run that was never queued and clears its delivery id, and reports whether it did. A
	// call that is about to queue the run then finds it ended.
	DiscardUnqueuedRun(ctx context.Context, id string) (bool, error)
	// SetRunDelegationJTI stamps the delegation issuance minted for a delegated
	// run at start,
	// so terminal-state transitions can revoke it.
	SetRunDelegationJTI(ctx context.Context, runID, jti string) error
	// InitRunAgentConfig records the digest of the agent config and the model a start attempt sends, each when
	// none is set.
	InitRunAgentConfig(ctx context.Context, runID, digest, model string, reasoning effort.Level) error
	// SetRunAgentConfig replaces the digest, model and skills with the session's snapshot. An empty model keeps the
	// recorded one. A retry after the first recorded skill load leaves the snapshot unchanged.
	SetRunAgentConfig(ctx context.Context, runID, digest, model string, reasoning effort.Level, skills json.RawMessage) error
	// RunSkillsWithUsage adds observed loads to the run's skill snapshot for the run detail.
	RunSkillsWithUsage(ctx context.Context, tenantID, runID string) (json.RawMessage, error)
	// TerminateRun ends a live run as terminated and marks the run deleted. It returns the run.
	TerminateRun(ctx context.Context, id string) (*Run, error)
	// CancelRunsByAgentType moves every unfinished run of an agent type to a terminal state and
	// returns them. Agent deletion uses the IDs to delete sandbox containers and the JTIs to revoke delegations.
	CancelRunsByAgentType(ctx context.Context, agentTypeID string) ([]Run, error)
	// RecordSandboxDeleted records the removal of the run's sandbox once.
	RecordSandboxDeleted(ctx context.Context, run Run) error
	// ReapStaleRuns ends runs that nothing else will end and returns them in their new state:
	//   - failed:    starting or active for longer than staleDuration, and pending runs that
	//                were never queued. A queued run is the scheduler's, however long it waits.
	//   - completed: idle for longer than idleLimit. The run's session owns its idle timeout,
	//                so idleLimit must outlast the longest one an agent can set.
	//
	// An active run is ended after activeSilence with no events instead; zero, or a value
	// above staleDuration, means staleDuration.
	ReapStaleRuns(ctx context.Context, staleDuration, activeSilence, idleLimit time.Duration) ([]Run, error)
	// IdleRunsSince returns the runs, of every tenant, on an instance and idle since before the given time.
	IdleRunsSince(ctx context.Context, before time.Time) ([]Run, error)
	// TouchActiveRun marks an active run as alive, which ReapStaleRuns leaves alone.
	TouchActiveRun(ctx context.Context, id string) error
	// EndedRunsWithSandbox returns the runs, of every tenant, that ended or were deleted and still have a sandbox
	// instance the registry has not marked lost.
	EndedRunsWithSandbox(ctx context.Context) ([]Run, error)
	// HostInstances returns the instances, of every tenant, that are bound to an agent, draining ones included.
	HostInstances(ctx context.Context) ([]string, error)
	// EndedRuns returns those of the runs that ended. One without a row is not among them.
	EndedRuns(ctx context.Context, ids []string) ([]string, error)
	// EndRunsWithoutInstance ends the active, idle and completing runs whose instance is in gone, has no
	// registry row or is lost: active → failed, idle and completing → completed. It returns them in their new state.
	EndRunsWithoutInstance(ctx context.Context, gone ...string) ([]Run, error)
	// EndRunsOfInstance ends the runs of one instance whose container has stopped, and no others.
	EndRunsOfInstance(ctx context.Context, instanceID string) ([]Run, error)

	// ── Events ────────────────────────────────────────────────────────────────

	AppendRunEvent(ctx context.Context, e RunEvent) (int64, error)
	ListRunEvents(ctx context.Context, runID string, afterSeqNo int64) ([]RunEvent, error)

	// SetRunSummary persists the LLM-generated task summary for a run.
	// Called asynchronously after run start; a failure does not affect the run.
	SetRunSummary(ctx context.Context, runID, summary string) error

	// ── Messages ──────────────────────────────────────────────────────────────

	// AppendRunMessage records the message and links the run with the message's sources.
	// A failed link is returned as linkErr with the message still recorded.
	AppendRunMessage(ctx context.Context, m RunMessage) (linkErr error, err error)
	// LinkRunSources adds sources to a run of the tenant and links it. A failed
	// link is returned as linkErr with the sources still recorded.
	LinkRunSources(ctx context.Context, tenantID, runID string, sources []RunSource) (linkErr error, err error)
}

// DraftRepository is the persistence interface for agent type draft operations.
// A draft has no invariants: the payload is opaque JSON. Ownership (tenant +
// created_by) is enforced by the service layer from verified claims;
// ListDrafts additionally filters at the query so a caller only ever sees
// their own drafts.
type DraftRepository interface {
	CreateDraft(ctx context.Context, d AgentTypeDraft) error
	GetDraft(ctx context.Context, id string) (*AgentTypeDraft, error)
	ListDrafts(ctx context.Context, tenantID, createdBy string) ([]AgentTypeDraft, error)
	// UpdateDraft fully replaces the draft payload and bumps updated_at.
	UpdateDraft(ctx context.Context, id string, payload json.RawMessage) error
	DeleteDraft(ctx context.Context, id string) error
	// DeleteDraftsOlderThan removes drafts whose updated_at predates cutoff and
	// returns how many were deleted. Used by the draft reaper.
	DeleteDraftsOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}

// EnvironmentRepository is the persistence interface for environment operations.
type EnvironmentRepository interface {
	CreateEnvironment(ctx context.Context, env Environment) error
	GetEnvironment(ctx context.Context, tenantID, id string) (*Environment, error)
	ListEnvironments(ctx context.Context, tenantID string) ([]Environment, error)
	UpdateEnvironment(ctx context.Context, env Environment) error
	DeleteEnvironment(ctx context.Context, tenantID, id string) error
}

// Repository is the combined persistence interface for keelgate-agents.
// It is retained for backward-compatibility; most new code should depend on
// AgentTypeRepository, RunRepository, or EnvironmentRepository directly.
type Repository interface {
	AgentTypeRepository
	RunRepository
	EnvironmentRepository
	DraftRepository
}
