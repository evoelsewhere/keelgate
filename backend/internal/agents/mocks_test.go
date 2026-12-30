package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

// Compile-time interface checks.
var _ AgentTypeRepository = (*mockRepository)(nil)
var _ RunRepository = (*mockRepository)(nil)
var _ provisioner = (*mockRuntime)(nil)
var _ smClient = (*mockSMClient)(nil)

// ── mockRepository ────────────────────────────────────────────────────────────

type mockRepository struct {
	mu sync.Mutex
	// grantLocks holds one mutex per agent type id, as WithGrantLock takes it.
	grantLocks sync.Map
	// lostInstances are the instances the registry no longer holds.
	lostInstances []string
	// failureCodes holds the run_error code each MarkRunFailed carried in its context.
	failureCodes map[string]string
	// runModels holds the model each run was started with.
	runModels  map[string]string
	agentTypes map[string]*AgentType
	slugIndex  map[string]*AgentType // tenantID+":"+slug → AgentType
	// deleted holds soft-deleted agent types. They leave agentTypes and slugIndex.
	deleted map[string]*AgentType
	runs    map[string]*Run
	// usage holds seeded run totals by run id and usageCalls counts RunUsageTotals calls.
	usage      map[string]RunUsage
	usageCalls int
	envs       map[string]*Environment
	events     map[string][]RunEvent
	messages   []RunMessage
	nextSeqNo  int64

	createAgentTypeErr   error
	getAgentTypeErr      error
	listAgentTypesErr    error
	setAgentTypeStateErr error
	deleteAgentTypeErr   error
	createRunErr         error
	linkErr              error // returned as the link error of a start or join that still succeeds
	getRunErr            error
	listRunsErr          error
	// lastRunList is the query ListRuns last received. The SQL filters are tested against Postgres.
	lastRunList            RunListQuery
	setRunStateErr         error
	setRunDelegationJTIErr error
	initRunAgentConfigErr  error
	setRunAgentConfigErr   error
	terminateRunErr        error
	sandboxDeleted         []string
	// notBefore is when each failed start may be tried again.
	notBefore []time.Time
	// waits holds what each release stored, ahead what RunsAhead returns and line what RunLine does.
	waits []*RunWait
	ahead []runAhead
	line  line
	// pauseEnd is when the last pause of new runs ended.
	pauseEnd time.Time
	// movedRuns holds the runs moved to the front, and moveErr fails a move.
	movedRuns []string
	moveErr   error
	// queued lists the runs QueueRun made claimable, and released counts ReleaseRunClaim calls.
	queued   []string
	released int
	// reclaims counts stale-claim sweeps.
	reclaims int
	// agentLock stands in for the agent's advisory lock, and agentLockHeld reports whether it is held.
	agentLock         sync.Mutex
	agentLockHeld     atomic.Bool
	agentLockCalls    atomic.Int32
	appendRunEventErr error
	listRunEventsErr  error
	// onAppendMessage runs once a message is recorded, with mu held.
	onAppendMessage func()
	// onSetRunState runs before a state is set, with mu held.
	onSetRunState       func()
	appendRunMessageErr error

	outcomesScope RunScope

	// sandboxRows lists the runs with a sandbox row, which the registry holds in Postgres.
	sandboxRows func() []string
	// hostInstances are the instances bound to an agent.
	hostInstances []string

	// Run stats: the canned result and the arguments the service passed.
	statsResult  RunStats
	statsScope   RunScope
	failures     []failedRuns
	activityErr  error
	usageScope   RunScope
	usageTenant  string
	usageReadErr error
	getBySlugErr error
}

func newMockRepository() *mockRepository {
	return &mockRepository{
		agentTypes: make(map[string]*AgentType),
		slugIndex:  make(map[string]*AgentType),
		deleted:    make(map[string]*AgentType),
		runs:       make(map[string]*Run),
		envs:       make(map[string]*Environment),
		events:     make(map[string][]RunEvent),
	}
}

func (m *mockRepository) CreateAgentType(_ context.Context, at AgentType) error {
	if m.createAgentTypeErr != nil {
		return m.createAgentTypeErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := at.TenantID + ":" + at.Slug
	if _, ok := m.slugIndex[key]; ok {
		return ErrSlugTaken
	}
	cp := at
	cp.CreationBudget = at.Budget
	m.agentTypes[at.ID] = &cp
	m.slugIndex[key] = &cp
	return nil
}

func (m *mockRepository) GetAgentType(_ context.Context, id string) (*AgentType, error) {
	if m.getAgentTypeErr != nil {
		return nil, m.getAgentTypeErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	at, ok := m.agentTypes[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *at
	return &cp, nil
}

func (m *mockRepository) GetAgentTypeWithDeleted(ctx context.Context, id string) (*AgentType, error) {
	m.mu.Lock()
	at, ok := m.deleted[id]
	m.mu.Unlock()
	if ok {
		cp := *at
		return &cp, nil
	}
	return m.GetAgentType(ctx, id)
}

func (m *mockRepository) ListAgentTypesWithDeleted(ctx context.Context, tenantID string) ([]AgentType, error) {
	out, err := m.ListAgentTypes(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, at := range m.deleted {
		if at.TenantID == tenantID {
			out = append(out, *at)
		}
	}
	return out, nil
}

func (m *mockRepository) GetAgentTypeBySlug(_ context.Context, tenantID, slug string) (*AgentType, error) {
	if m.getBySlugErr != nil {
		return nil, m.getBySlugErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	at, ok := m.slugIndex[tenantID+":"+slug]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *at
	return &cp, nil
}

func (m *mockRepository) ListAgentTypes(_ context.Context, tenantID string) ([]AgentType, error) {
	if m.listAgentTypesErr != nil {
		return nil, m.listAgentTypesErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []AgentType
	for _, at := range m.agentTypes {
		if at.TenantID == tenantID {
			out = append(out, *at)
		}
	}
	return out, nil
}

func (m *mockRepository) ListActiveAgentTypes(context.Context) ([]AgentType, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []AgentType
	for _, at := range m.agentTypes {
		if at.State == AgentTypeStateActive {
			out = append(out, *at)
		}
	}
	return out, nil
}

func (m *mockRepository) ListAgentTypesByBundle(_ context.Context, tenantID, slug string) ([]AgentType, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []AgentType
	for _, at := range m.agentTypes {
		if at.TenantID == tenantID && slices.Contains(at.Bundles, slug) {
			out = append(out, *at)
		}
	}
	return out, nil
}

func (m *mockRepository) ListAgentTypesByEnvironment(_ context.Context, tenantID, environmentID string) ([]AgentType, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []AgentType
	for _, at := range m.agentTypes {
		if at.TenantID != tenantID {
			continue
		}
		for _, e := range at.Environments {
			if e.EnvironmentID == environmentID {
				out = append(out, *at)
			}
		}
	}
	return out, nil
}

func (m *mockRepository) ListAllAgentTypeSlugs(_ context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, at := range m.agentTypes {
		if !seen[at.Slug] {
			seen[at.Slug] = true
			out = append(out, at.Slug)
		}
	}
	return out, nil
}

func (m *mockRepository) UpdateAgentType(_ context.Context, at AgentType) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	saved, ok := m.agentTypes[at.ID]
	if !ok {
		return ErrNotFound
	}
	cp := at
	cp.State = saved.State // The SQL does not write the state.
	m.agentTypes[at.ID] = &cp
	return nil
}

func (m *mockRepository) SetAgentTypeState(_ context.Context, id string, from, to AgentTypeState) error {
	if m.setAgentTypeStateErr != nil {
		return m.setAgentTypeStateErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	at, ok := m.agentTypes[id]
	if !ok {
		return ErrNotFound
	}
	if at.State != from {
		return ErrConflict
	}
	at.State = to
	if to == AgentTypeStateActive {
		at.ActivatedAt = time.Now().UTC()
	}
	return nil
}

func (m *mockRepository) DeleteAgentType(_ context.Context, id string) error {
	if m.deleteAgentTypeErr != nil {
		return m.deleteAgentTypeErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	at, ok := m.agentTypes[id]
	if !ok {
		return ErrNotFound
	}
	delete(m.slugIndex, at.TenantID+":"+at.Slug)
	delete(m.agentTypes, id)
	return nil
}

func (m *mockRepository) SoftDeleteAgentType(_ context.Context, id string) error {
	if m.deleteAgentTypeErr != nil {
		return m.deleteAgentTypeErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	at, ok := m.agentTypes[id]
	if !ok {
		return ErrNotFound
	}
	delete(m.slugIndex, at.TenantID+":"+at.Slug)
	delete(m.agentTypes, id)
	cp := *at
	cp.State = AgentTypeStateDeleted
	cp.Environments = nil
	m.deleted[id] = &cp
	return nil
}

func (m *mockRepository) GetRunByDelivery(_ context.Context, tenantID, triggerID, deliveryID, agentTypeID string, attempt int) (*Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.runs {
		if r.TenantID == tenantID && r.StartedBy != nil && r.StartedBy.TriggerID == triggerID && r.StartedBy.DeliveryID == deliveryID && r.AgentTypeID == agentTypeID && max(r.attempt, 1) == attempt {
			cp := *r
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

func (m *mockRepository) OpenRerun(_ context.Context, tenantID, runID string) (*Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.openRerunLocked(tenantID, runID); r != nil {
		cp := *r
		return &cp, nil
	}
	return nil, ErrNotFound
}

func (m *mockRepository) openRerunLocked(tenantID, runID string) *Run {
	for _, r := range m.runs {
		if runID != "" && r.TenantID == tenantID && r.RerunOf == runID && !r.State.Terminal() {
			return r
		}
	}
	return nil
}

func (m *mockRepository) FirstMessage(_ context.Context, runID string) (firstMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[runID]
	if !ok {
		return firstMessage{}, ErrNotFound
	}
	first := firstMessage{Content: r.InitialMessage, Tagged: r.InitialTagged != "", RecordDeleted: r.RecordDeletedAt != nil}
	if evs := m.events[runID]; len(evs) > 0 {
		var p humanMessagePayload
		if err := json.Unmarshal(evs[0].Payload, &p); err != nil {
			return firstMessage{}, err
		}
		first.Mentions, first.Event = p.Mentions, p.Event
	}
	return first, nil
}

func (m *mockRepository) HasLaterMessage(_ context.Context, runID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.ContainsFunc(m.messages, func(msg RunMessage) bool { return msg.RunID == runID }), nil
}

func (m *mockRepository) CreateRun(_ context.Context, r Run) (bool, error, error) {
	if m.createRunErr != nil {
		return false, nil, m.createRunErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.openRerunLocked(r.TenantID, r.RerunOf) != nil {
		return false, nil, nil
	}
	if r.StartedBy != nil && r.StartedBy.TriggerID != "" && r.StartedBy.DeliveryID != "" {
		for _, e := range m.runs {
			if e.TenantID == r.TenantID && e.StartedBy != nil && e.StartedBy.TriggerID == r.StartedBy.TriggerID && e.StartedBy.DeliveryID == r.StartedBy.DeliveryID && e.AgentTypeID == r.AgentTypeID && max(e.attempt, 1) == max(r.attempt, 1) {
				return false, nil, nil
			}
		}
	}
	cp := r
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = time.Now()
	}
	m.runs[r.ID] = &cp
	m.setRunModelLocked(r.ID, cp.ModelID)
	return true, m.linkErr, nil
}

func (m *mockRepository) GetRun(_ context.Context, id string) (*Run, error) {
	if m.getRunErr != nil {
		return nil, m.getRunErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *r
	cp.IdentityMode = m.runIdentityModeLocked(r)
	// Postgres reads the initial message only when claiming a run.
	cp.InitialMessage = ""
	return &cp, nil
}

// runIdentityModeLocked mirrors the postgres agent_types join: run reads carry
// the agent type's identity mode. Callers must hold m.mu.
func (m *mockRepository) runIdentityModeLocked(r *Run) IdentityMode {
	if at, ok := m.agentTypes[r.AgentTypeID]; ok {
		return at.IdentityMode.OrDefault()
	}
	return r.IdentityMode.OrDefault()
}

func (m *mockRepository) RunSkillsWithUsage(_ context.Context, tenantID, runID string) (json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if run := m.runs[runID]; run != nil && run.TenantID == tenantID {
		return run.Skills, nil
	}
	return nil, ErrNotFound
}

// RunUsageTotals returns the seeded totals and counts the calls, so a test can
// assert a page costs one query.
func (m *mockRepository) RunUsageTotals(_ context.Context, _ string, runIDs []string) (map[string]RunUsage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.usageCalls++
	out := map[string]RunUsage{}
	for _, id := range runIDs {
		if u, ok := m.usage[id]; ok {
			out[id] = u
		}
	}
	return out, nil
}

func (m *mockRepository) ReadSkillUsage(_ context.Context, tenant string, scope RunScope, _ SkillUsageQuery) (SkillUsage, error) {
	m.usageScope, m.usageTenant = scope, tenant
	return SkillUsage{}, m.usageReadErr
}

func (m *mockRepository) CountRunOutcomes(_ context.Context, _ string, scope RunScope, _, _ time.Time) (RunOutcomes, error) {
	m.outcomesScope = scope
	return RunOutcomes{}, nil
}

func (m *mockRepository) RunStats(_ context.Context, _ string, scope RunScope, _, _ time.Time) (RunStats, error) {
	m.statsScope = scope
	return m.statsResult, nil
}

func (m *mockRepository) RunActivity(_ context.Context, _ string, scope RunScope, w usagewindow.Window) (RunActivity, error) {
	m.statsScope = scope
	return newRunActivity(w), m.activityErr
}

func (m *mockRepository) RunFailures(_ context.Context, _ string, scope RunScope, from, to time.Time) (RunFailures, error) {
	m.statsScope = scope
	return newRunFailures(from, to, m.failures), m.activityErr
}

// scopeMatches mirrors appendScope's agent-type and own-run clauses.
func scopeMatches(scope RunScope, r *Run) bool {
	if len(scope.OnlyAgentTypeIDs) > 0 && !slices.Contains(scope.OnlyAgentTypeIDs, r.AgentTypeID) {
		return false
	}
	own := scope.Own && scope.Vis.Subject != "" && r.CreatedBy == scope.Vis.Subject
	return own || slices.Contains(scope.AgentTypeIDs, r.AgentTypeID)
}

// ListRuns mirrors the SQL: scope (agent types and delegated visibility),
// states, the keyset cursor, ORDER BY created_at DESC, id DESC, and LIMIT.
func (m *mockRepository) ListRuns(_ context.Context, tenantID string, q RunListQuery) ([]Run, error) {
	if m.listRunsErr != nil {
		return nil, m.listRunsErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastRunList = q
	vis := q.Scope.Vis
	var out []Run
	for _, r := range m.runs {
		if r.TenantID != tenantID || !scopeMatches(q.Scope, r) {
			continue
		}
		if len(q.States) > 0 && !slices.Contains(q.States, r.State) {
			continue
		}
		if q.StartedByTrigger && r.StartedBy == nil {
			continue
		}
		if !q.CreatedAfter.IsZero() && r.CreatedAt.Before(q.CreatedAfter) {
			continue
		}
		if !q.CreatedBefore.IsZero() && !r.CreatedAt.Before(q.CreatedBefore) {
			continue
		}
		if a := q.After; a != nil && (r.CreatedAt.After(a.CreatedAt) || (r.CreatedAt.Equal(a.CreatedAt) && r.ID >= a.ID)) {
			continue
		}
		mode := m.runIdentityModeLocked(r)
		if !vis.SeeAll && mode == IdentityModeDelegated && (vis.Subject == "" || r.CreatedBy != vis.Subject) {
			continue
		}
		cp := *r
		cp.IdentityMode = mode
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (m *mockRepository) SetRunState(ctx context.Context, id string, from, to RunState) error {
	// Postgres refuses a write on a canceled context.
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.setRunStateErr != nil {
		return m.setRunStateErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.onSetRunState != nil {
		m.onSetRunState()
	}
	r, ok := m.runs[id]
	if !ok {
		return ErrNotFound
	}
	if r.State != from || r.State.Terminal() || r.DeletedAt != nil {
		return ErrConflict
	}
	r.State = to
	return nil
}

// AssignInstance ignores the claim token. TestPostgres_AssignInstanceFencedByClaim covers the fence.
func (m *mockRepository) AssignInstance(_ context.Context, runID string, _ time.Time, instanceID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[runID]
	if !ok || r.State != RunStatePending {
		return ErrConflict
	}
	now := time.Now()
	r.InstanceID = instanceID
	r.State = RunStateStarting
	r.StartedAt = &now
	return nil
}

// QueueRun records the run as queued.
func (m *mockRepository) QueueRun(_ context.Context, runID string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[runID]
	if !ok || r.State != RunStatePending {
		return ErrConflict
	}
	m.queued = append(m.queued, runID)
	return nil
}

// ReleaseRunClaim returns the run to pending and counts the release.
func (m *mockRepository) ReleaseRunClaim(_ context.Context, id string, _, _ time.Time, wait *RunWait) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok || (r.State != RunStatePending && r.State != RunStateStarting) {
		return ErrConflict
	}
	r.State, r.InstanceID = RunStatePending, ""
	m.released++
	m.waits = append(m.waits, wait)
	return nil
}

// PauseEnd returns the end the test set.
func (m *mockRepository) PauseEnd(context.Context) (time.Time, error) { return m.pauseEnd, nil }

// RunsAhead returns the runs the test put before every run.
func (m *mockRepository) RunsAhead(context.Context, string) ([]runAhead, error) { return m.ahead, nil }

// MoveRunToFront records the run and returns what the test set.
func (m *mockRepository) MoveRunToFront(_ context.Context, _, runID string) (bool, error) {
	m.movedRuns = append(m.movedRuns, runID)
	return m.moveErr == nil, m.moveErr
}

// RunLine returns the line the test set.
func (m *mockRepository) RunLine(context.Context, string) (line, error) { return m.line, nil }

func (m *mockRepository) ReleaseFailedStart(ctx context.Context, id string, claimedAt, notBefore time.Time, startInstance string) error {
	if err := m.ReleaseRunClaim(ctx, id, claimedAt, notBefore, &RunWait{Reason: WaitRetry}); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[id].StartFailures++
	m.runs[id].StartInstance = startInstance
	m.notBefore = append(m.notBefore, notBefore)
	return nil
}

// ClaimPendingRuns returns the queued runs that are still pending. It keeps no
// claim, so a run returned once comes back until it leaves pending.
func (m *mockRepository) ClaimPendingRuns(_ context.Context, limit int, _ time.Time) ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Run
	for _, id := range m.queued {
		if r := m.runs[id]; r != nil && r.State == RunStatePending && len(out) < limit {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (m *mockRepository) ReclaimStaleRunClaims(context.Context, time.Time) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reclaims++
	return nil, nil
}

func (m *mockRepository) ReleaseRunDelivery(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.runs[id]; ok && r.StartedBy != nil {
		sb := *r.StartedBy
		sb.DeliveryID = ""
		r.StartedBy = &sb
	}
	return nil
}

// DiscardUnqueuedRun fails a run that is not among the queued ones and frees its delivery.
func (m *mockRepository) DiscardUnqueuedRun(ctx context.Context, id string) (bool, error) {
	m.mu.Lock()
	r, ok := m.runs[id]
	unqueued := ok && !slices.Contains(m.queued, id) && (r.State == RunStatePending || r.State == RunStateFailed)
	m.mu.Unlock()
	if !unqueued {
		return false, nil
	}
	return true, errors.Join(m.MarkRunFailed(ctx, id), m.ReleaseRunDelivery(ctx, id))
}

func (m *mockRepository) MarkRunFailed(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.runs[id]; ok && !r.State.Terminal() {
		r.State = RunStateFailed
		if m.failureCodes == nil {
			m.failureCodes = map[string]string{}
		}
		f, _ := failureOf(ctx)
		m.failureCodes[id] = f.code
	}
	return nil
}

// ListEnvironmentsByIDs returns the seeded environments of a tenant in the order of ids.
func (m *mockRepository) ListEnvironmentsByIDs(_ context.Context, tenantID string, ids []string) ([]Environment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Environment{}
	for _, id := range ids {
		if e, ok := m.envs[id]; ok && e.TenantID == tenantID {
			out = append(out, *e)
		}
	}
	return out, nil
}

// GetEnvironment returns a seeded environment within its tenant.
func (m *mockRepository) GetEnvironment(_ context.Context, tenantID, id string) (*Environment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.envs[id]
	if !ok || e.TenantID != tenantID {
		return nil, ErrNotFound
	}
	cp := *e
	return &cp, nil
}

func (m *mockRepository) SetRunEnvironment(_ context.Context, runID string, environmentID *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[runID]
	if !ok {
		return ErrNotFound
	}
	r.EnvironmentID = environmentID
	return nil
}

func (m *mockRepository) InitRunAgentConfig(_ context.Context, runID, digest, model string, reasoning effort.Level) error {
	if m.initRunAgentConfigErr != nil {
		return m.initRunAgentConfigErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.runs[runID]; ok && r.AgentConfig == nil {
		r.AgentConfig, r.ReasoningEffort = &digest, reasoning
	}
	if m.runModels[runID] == "" {
		m.setRunModelLocked(runID, model)
	}
	return nil
}

func (m *mockRepository) setRunModelLocked(runID, model string) {
	r, ok := m.runs[runID]
	if !ok || model == "" {
		return
	}
	r.ModelID = model
	if m.runModels == nil {
		m.runModels = map[string]string{}
	}
	m.runModels[runID] = model
}

func (m *mockRepository) SetRunAgentConfig(_ context.Context, runID, digest, model string, reasoning effort.Level, skills json.RawMessage) error {
	if m.setRunAgentConfigErr != nil {
		return m.setRunAgentConfigErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.runs[runID]; ok {
		r.AgentConfig, r.Skills = &digest, skills
	}
	m.setRunModelLocked(runID, model)
	return nil
}

func (m *mockRepository) ListOpenRunModels(_ context.Context, agentTypeID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var models []string
	for id, model := range m.runModels {
		if r, ok := m.runs[id]; ok && r.AgentTypeID == agentTypeID && !r.State.Terminal() && !slices.Contains(models, model) {
			models = append(models, model)
		}
	}
	slices.Sort(models)
	return models, nil
}

func (m *mockRepository) SetRunDelegationJTI(_ context.Context, runID, jti string) error {
	if m.setRunDelegationJTIErr != nil {
		return m.setRunDelegationJTIErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Mirror postgres: zero rows affected (run gone) is not an error.
	if r, ok := m.runs[runID]; ok {
		r.DelegationJTI = &jti
	}
	return nil
}

func (m *mockRepository) TerminateRun(_ context.Context, id string) (*Run, error) {
	if m.terminateRunErr != nil {
		return nil, m.terminateRunErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok || r.DeletedAt != nil {
		return nil, ErrNotFound
	}
	now := time.Now()
	if !r.State.Terminal() {
		r.State, r.CompletedAt = RunStateTerminated, &now
	}
	r.DeletedAt = &now
	cp := *r
	return &cp, nil
}

func (m *mockRepository) RecordSandboxDeleted(_ context.Context, run Run) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sandboxDeleted = append(m.sandboxDeleted, run.ID)
	return nil
}

func (m *mockRepository) CancelRunsByAgentType(_ context.Context, agentTypeID string) ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var cancelled []Run
	for _, r := range m.runs {
		if r.AgentTypeID != agentTypeID {
			continue
		}
		switch r.State {
		case RunStateIdle, RunStateCompleting:
			r.State = RunStateCompleted
		case RunStatePending, RunStateStarting, RunStateActive:
			r.State = RunStateFailed
		default:
			continue
		}
		cancelled = append(cancelled, *r)
	}
	return cancelled, nil
}

func (m *mockRepository) StartingRunsPerInstance(_ context.Context, agentTypeID string, assignedSince time.Time) (map[string]int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	counts := map[string]int{}
	for _, r := range m.runs {
		if r.AgentTypeID != agentTypeID {
			continue
		}
		occupies, _ := r.State.OccupiesInstance()
		recent := occupies && r.State != RunStatePending && r.StartedAt != nil && r.StartedAt.After(assignedSince)
		if r.State == RunStateStarting || recent {
			counts[r.InstanceID]++
		}
	}
	return counts, nil
}

// instanceCounts counts the agent's runs whose state matches, keyed by instance name.
func (m *mockRepository) instanceCounts(agentTypeID string, match func(RunState) bool) map[string]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	counts := map[string]int{}
	for _, r := range m.runs {
		if r.AgentTypeID == agentTypeID && match(r.State) {
			counts[r.InstanceID]++
		}
	}
	return counts
}

func (m *mockRepository) AgentRunCounts(_ context.Context, agentTypeID string) (AgentRunCounts, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var c AgentRunCounts
	for _, r := range m.runs {
		if r.AgentTypeID != agentTypeID {
			continue
		}
		switch r.State {
		case RunStatePending:
			c.Pending++
		case RunStateStarting:
			c.Starting++
		case RunStateActive, RunStateIdle, RunStateCompleting:
			c.Active++
		}
	}
	return c, nil
}

// WithAgentLock serialises fn per repository and records that the lock is held while it runs.
func (m *mockRepository) WithGrantLock(ctx context.Context, id string, fn func(ctx context.Context) error) error {
	lock, _ := m.grantLocks.LoadOrStore(id, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	return fn(ctx)
}

func (m *mockRepository) WithAgentLock(ctx context.Context, _ string, fn func(ctx context.Context) error) error {
	m.agentLockCalls.Add(1)
	m.agentLock.Lock()
	defer m.agentLock.Unlock()
	m.agentLockHeld.Store(true)
	defer m.agentLockHeld.Store(false)
	return fn(ctx)
}

func (m *mockRepository) TouchActiveRun(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.runs[id]; ok && r.State == RunStateActive {
		r.UpdatedAt = time.Now()
	}
	return nil
}

func (m *mockRepository) ReapStaleRuns(_ context.Context, staleDuration, activeSilence, idleLimit time.Duration) (reaped []Run, err error) {
	if activeSilence <= 0 || activeSilence > staleDuration {
		activeSilence = staleDuration
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.runs {
		cutoff := time.Now().Add(-staleDuration)
		switch r.State {
		case RunStateActive:
			cutoff = time.Now().Add(-activeSilence)
		case RunStateIdle:
			cutoff = time.Now().Add(-idleLimit)
		case RunStatePending:
			// A queued run is the scheduler's.
			if slices.Contains(m.queued, r.ID) {
				continue
			}
		}
		if r.UpdatedAt.IsZero() || r.UpdatedAt.After(cutoff) {
			continue
		}
		// Recent events act as a liveness heartbeat (mirrors the NOT EXISTS clause in
		// PostgresRepository.ReapStaleRuns): an actively-streaming run is not reaped.
		recentEvent := false
		for _, e := range m.events[r.ID] {
			if e.CreatedAt.After(cutoff) {
				recentEvent = true
				break
			}
		}
		if recentEvent {
			continue
		}
		switch r.State {
		case RunStateActive, RunStateStarting, RunStatePending:
			r.State = RunStateFailed
		case RunStateIdle:
			r.State = RunStateCompleted
		default:
			continue
		}
		reaped = append(reaped, *r)
	}
	return reaped, nil
}

func (m *mockRepository) EndRunsOfInstance(ctx context.Context, id string) ([]Run, error) {
	return m.EndRunsWithoutInstance(ctx, id)
}

func (m *mockRepository) EndRunsWithoutInstance(_ context.Context, gone ...string) (ended []Run, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.runs {
		if !slices.Contains(gone, r.InstanceID) && !slices.Contains(m.lostInstances, r.InstanceID) {
			continue
		}
		switch r.State {
		case RunStateActive:
			r.State = RunStateFailed
		case RunStateIdle, RunStateCompleting:
			r.State = RunStateCompleted
		default:
			continue
		}
		ended = append(ended, *r)
	}
	return ended, nil
}

func (m *mockRepository) IdleRunsSince(_ context.Context, before time.Time) ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Run
	for _, r := range m.runs {
		if r.State == RunStateIdle && r.InstanceID != "" && r.UpdatedAt.Before(before) {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (m *mockRepository) AppendRunEvent(_ context.Context, e RunEvent) (int64, error) {
	if m.appendRunEventErr != nil {
		return 0, m.appendRunEventErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextSeqNo++
	e.SequenceNo = m.nextSeqNo
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	m.events[e.RunID] = append(m.events[e.RunID], e)
	return e.SequenceNo, nil
}

// EndedRunsWithSandbox mirrors the Postgres query: ended or deleted runs that still have a sandbox row.
func (m *mockRepository) EndedRunsWithSandbox(context.Context) ([]Run, error) {
	if m.sandboxRows == nil {
		return nil, nil
	}
	rows := m.sandboxRows()
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Run
	for _, id := range rows {
		if r, ok := m.runs[id]; ok && (r.State.Terminal() || r.DeletedAt != nil) {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (m *mockRepository) HostInstances(context.Context) ([]string, error) {
	return m.hostInstances, nil
}

func (m *mockRepository) EndedRuns(_ context.Context, ids []string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		r, ok := m.runs[id]
		return !ok || !r.State.Terminal()
	}), nil
}

func (m *mockRepository) ListRunEvents(_ context.Context, runID string, afterSeqNo int64) ([]RunEvent, error) {
	if m.listRunEventsErr != nil {
		return nil, m.listRunEventsErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []RunEvent
	for _, e := range m.events[runID] {
		if e.SequenceNo > afterSeqNo {
			out = append(out, e)
		}
	}
	return out, nil
}

func (m *mockRepository) LinkRunSources(_ context.Context, tenantID, runID string, sources []RunSource) (error, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[runID]
	if !ok || r.TenantID != tenantID {
		return nil, ErrNotFound
	}
	r.Sources = mergeRunSources(r.Sources, sources)
	return nil, nil
}

func (m *mockRepository) AppendRunMessage(_ context.Context, msg RunMessage) (error, error) {
	if m.appendRunMessageErr != nil {
		return nil, m.appendRunMessageErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.messages = append(m.messages, msg)
	if m.onAppendMessage != nil {
		m.onAppendMessage()
	}
	if r, ok := m.runs[msg.RunID]; ok {
		r.Sources = mergeRunSources(r.Sources, msg.Sources)
	}
	return m.linkErr, nil
}

// SetRunSummary mirrors the real postgres set-once semantics: the first summary
// wins (WHERE summary IS NULL) and a missing run is a no-op returning nil
// (UPDATE affects 0 rows). Keep this in sync with PostgresRepository.SetRunSummary.
func (m *mockRepository) SetRunSummary(_ context.Context, runID, summary string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, r := range m.runs {
		if r.ID == runID {
			if m.runs[i].Summary == nil {
				m.runs[i].Summary = &summary
			}
			return nil
		}
	}
	return nil
}

// ── mockRuntime ───────────────────────────────────────────────────────────────────

type mockRuntime struct {
	// unknownScopes are the scopes no service has registered, and unknownErr makes the question fail.
	unknownScopes []string
	unknownErr    error
	// noted holds the agents whose queued run was noted.
	noted []string
	// reserveErr makes ReserveSandbox fail. reserved holds the bytes kept per run.
	reserveErr error
	reserved   map[string]int64
	mu         sync.Mutex
	// addrErr makes InstanceAddr fail.
	addrErr                 error
	provisionedAgentTypes   []string
	provisionedMissing      []string
	deprovisionedAgentTypes []string
	deletedSandboxes        []string
	// noReady makes Instances report no instance, and unready one live instance that is not Ready.
	noReady, unready bool
	// live and liveErr are what LiveInstance reports.
	live    bool
	liveErr error

	provisionAgentTypeErr   error
	ensureAgentGrantErr     error
	deprovisionAgentTypeErr error
	// coldLive is what Instances reports from its second read on while noReady is set. bound records the pool instances BindInstance bound. bindErr fails every
	// bind, and a nil bindErr with bindOK unset reports a tenant with no pool.
	coldLive []agentInstance
	// memoryLimit is the memory of one instance, as those reads report it.
	memoryLimit int64
	coldReads   int
	bound       []string
	// boundBusy records whether each bind marked the instance busy, and markedBusy the instances MarkBusy marked.
	boundBusy  []bool
	markedBusy []string
	bindErr    error
	bindOK     bool
	// onBind runs inside a successful BindInstance when set.
	onBind func()
	// onDeprovision runs inside DeprovisionAgentType when set.
	onDeprovision func()
	// readyInstances is how many instances Instances reports, named testInstanceID(i). Zero means one.
	readyInstances int
	// config is the agent config hash of the instances Instances reports, apart from oldInstances, the indexes of instances on
	// another config.
	config       string
	oldInstances []int
	// addrErrAfter makes InstanceAddr fail with addrErr only after that many calls.
	addrErrAfter int
	addrCalls    int
	// finished are the instances whose container exited.
	finished []string
	// outOfMemory are those of finished that ran out of memory.
	outOfMemory []string
	// goneInstances are the instances MarkBusy reports gone.
	goneInstances         []string
	sandboxEndpoint       string
	lookupSandbox         Sandbox
	lookupFound           bool
	lookupErr             error
	provisionSandboxCalls int
	provisionSpec         SandboxSpec
	provisionReused       bool
	// sandboxEnv and sandboxLive describe the run's sandbox container for SandboxEnvironment.
	sandboxEnv  string
	sandboxLive bool
	// sandboxImages overrides the SandboxImages. Unset serves a valid keelgate-base.
	sandboxImages       map[string]*si.SandboxImage
	imageLookups        atomic.Int32
	provisionSandboxErr error
	deleteSandboxErr    error
	// sandboxes are the runs whose sandbox container exists, and containersErr fails the listing of them.
	sandboxes     map[string]bool
	containersErr error
	// agentBudget is the budget the agent's grant carries.
	agentBudget *AgentBudget
}

func (m *mockRuntime) ProvisionAgentType(_ context.Context, at AgentType) error {
	if m.provisionAgentTypeErr != nil {
		return m.provisionAgentTypeErr
	}
	m.mu.Lock()
	m.provisionedAgentTypes = append(m.provisionedAgentTypes, at.ID)
	m.mu.Unlock()
	return nil
}

// ProvisionMissing records a create-only provision of the agent type.
func (m *mockRuntime) ProvisionMissing(_ context.Context, at AgentType) error {
	if m.provisionAgentTypeErr != nil {
		return m.provisionAgentTypeErr
	}
	m.mu.Lock()
	m.provisionedMissing = append(m.provisionedMissing, at.ID)
	m.mu.Unlock()
	return nil
}

func (m *mockRuntime) DeprovisionAgentType(_ context.Context, at AgentType) error {
	if m.onDeprovision != nil {
		m.onDeprovision()
	}
	if m.deprovisionAgentTypeErr != nil {
		return m.deprovisionAgentTypeErr
	}
	m.mu.Lock()
	m.deprovisionedAgentTypes = append(m.deprovisionedAgentTypes, at.ID)
	m.mu.Unlock()
	return nil
}

func (m *mockRuntime) Instances(_ context.Context, _ AgentType) (agentInstances, error) {
	if m.noReady {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.coldReads++; m.coldReads > 1 {
			return agentInstances{Live: m.coldLive, MemoryLimitBytes: m.memoryLimit}, nil
		}
		return agentInstances{}, nil
	}
	if m.unready {
		return agentInstances{Live: []agentInstance{{ID: testInstanceID(0), Config: m.config}}}, nil
	}
	insts := agentInstances{Finished: m.finished, OutOfMemory: m.outOfMemory}
	for i := range max(m.readyInstances, 1) {
		insts.Live = append(insts.Live, agentInstance{
			ID: testInstanceID(i), IP: testInstanceAddr(i), Ready: true,
			Config: m.config,
		})
		if slices.Contains(m.oldInstances, i) {
			insts.Live[i].Config = "stale"
		}
	}
	return insts, nil
}

func (m *mockRuntime) InstanceAddr(_ context.Context, id string) (string, error) {
	m.mu.Lock()
	m.addrCalls++
	fail := m.addrErr != nil && m.addrCalls > m.addrErrAfter
	m.mu.Unlock()
	if fail {
		return "", m.addrErr
	}
	// A run seeded with no instance ID reaches the first instance.
	var i int
	_, _ = fmt.Sscanf(id, "inst-%d", &i)
	return testInstanceAddr(i), nil
}

func (m *mockRuntime) MarkBusy(_ context.Context, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.Contains(m.goneInstances, id) {
		return false, nil
	}
	m.markedBusy = append(m.markedBusy, id)
	return true, nil
}

// testInstanceID is the ID of the mock instance at index i.
func testInstanceID(i int) string { return fmt.Sprintf("inst-%d", i) }

// testInstanceAddr is the address of the mock instance at index i.
func testInstanceAddr(i int) string { return fmt.Sprintf("10.0.0.%d", i+1) }

// testTarget is the session-manager target of the mock instance at index i.
func testTarget(i int) sessionmanager.Target {
	return sessionmanager.TargetAt(testInstanceAddr(i))
}

func (m *mockRuntime) BindInstance(_ context.Context, _ AgentType, busy bool) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.bindErr != nil:
		return "", m.bindErr
	case !m.bindOK:
		return "", errNoPoolTenant
	}
	id := testInstanceID(len(m.bound))
	m.bound = append(m.bound, id)
	m.boundBusy = append(m.boundBusy, busy)
	if m.onBind != nil {
		m.onBind()
	}
	return id, nil
}

func (m *mockRuntime) ReserveSandbox(_ context.Context, _ AgentType, runID string, bytes int64, _ []dockerruntime.Ahead) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reserveErr != nil {
		return m.reserveErr
	}
	if m.reserved == nil {
		m.reserved = map[string]int64{}
	}
	m.reserved[runID] = bytes
	return nil
}

func (m *mockRuntime) NoteQueuedRun(_ context.Context, at AgentType) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.noted = append(m.noted, at.ID)
	return nil
}

func (m *mockRuntime) ReleaseSandbox(runID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.reserved, runID)
}

func (m *mockRuntime) LiveInstance(_ context.Context, _ AgentType, _ time.Duration) (bool, error) {
	return m.live, m.liveErr
}

func (m *mockRuntime) ProvisionSandbox(_ context.Context, run Run, _ string, spec SandboxSpec) (Sandbox, error) {
	m.provisionSpec = spec
	m.provisionSandboxCalls++
	if m.provisionSandboxErr != nil {
		return Sandbox{}, m.provisionSandboxErr
	}
	m.setSandbox(run.ID, true)
	ep := m.sandboxEndpoint
	if ep == "" {
		ep = "10.0.0.1:50051"
	}
	return Sandbox{Endpoint: ep, ExecToken: "test-exec-token", Created: !m.provisionReused}, nil
}

// validSandboxImage is a SandboxImage that passed validation.
func validSandboxImage(name, image, digest string) *si.SandboxImage {
	return &si.SandboxImage{
		ObjectMeta: dv1.ObjectMeta{Name: name},
		Spec:       si.Spec{Image: image},
		Status: si.Status{Image: image, Digest: digest, ObservedGeneration: 1, Conditions: []dv1.Condition{
			{Type: si.ConditionValid, Status: dv1.ConditionTrue, Reason: "Validated"},
		}},
	}
}

func (m *mockRuntime) SandboxImage(_ context.Context, _, name string) (*si.SandboxImage, error) {
	m.imageLookups.Add(1)
	if m.sandboxImages == nil && name == si.BaseName {
		return validSandboxImage(si.BaseName, "ghcr.io/evoelsewhere/keelgate-sandbox-base:1", "sha256:base"), nil
	}
	img, ok := m.sandboxImages[name]
	if !ok {
		return nil, ErrNotFound
	}
	return img, nil
}

func (m *mockRuntime) SandboxImages(_ context.Context, _ string) ([]si.SandboxImage, error) {
	out := make([]si.SandboxImage, 0, len(m.sandboxImages))
	for _, img := range m.sandboxImages {
		out = append(out, *img)
	}
	return out, nil
}

func (m *mockRuntime) LookupSandbox(_ context.Context, _, _ string) (Sandbox, bool, error) {
	if m.lookupErr != nil {
		return Sandbox{}, false, m.lookupErr
	}
	return m.lookupSandbox, m.lookupFound, nil
}

func (m *mockRuntime) setSandbox(runID string, exists bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sandboxes == nil {
		m.sandboxes = map[string]bool{}
	}
	if exists {
		m.sandboxes[runID] = true
		return
	}
	delete(m.sandboxes, runID)
}

// sandboxRuns lists the runs whose sandbox container exists.
func (m *mockRuntime) sandboxRuns() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Sorted(maps.Keys(m.sandboxes))
}

func (m *mockRuntime) SandboxEnvironment(_ context.Context, _, _ string) (string, bool, error) {
	return m.sandboxEnv, m.sandboxLive, nil
}

func (m *mockRuntime) DeleteSandbox(_ context.Context, runID, _ string) (bool, error) {
	if m.deleteSandboxErr != nil {
		return false, m.deleteSandboxErr
	}
	m.setSandbox(runID, false)
	m.mu.Lock()
	m.deletedSandboxes = append(m.deletedSandboxes, runID)
	m.mu.Unlock()
	return true, nil
}

func (m *mockRuntime) RunsWithContainer(context.Context) (map[string]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.sandboxes), m.containersErr
}

func (m *mockRuntime) GetAgentBudget(_ context.Context, _ AgentType) (*AgentBudget, error) {
	return m.agentBudget, nil
}

func (m *mockRuntime) EnsureAgentGrant(_ context.Context, _ AgentType) error {
	return m.ensureAgentGrantErr
}

func (m *mockRuntime) UnknownScopes(_ context.Context, at AgentType) ([]string, error) {
	var unknown []string
	for _, scope := range at.EffectiveGrantScopes() {
		if slices.Contains(m.unknownScopes, scope) {
			unknown = append(unknown, scope)
		}
	}
	return unknown, m.unknownErr
}

// ── mockSMClient ──────────────────────────────────────────────────────────────

type mockSMClient struct {
	// hosted is what Sessions answers. Without one the instance gives no list. onSessions runs before it.
	hosted      []string
	sessionsErr error
	onSessions  func()
	// runFolders are the runs that left folders on every instance, and deletedFolders those asked to delete.
	runFolders       []string
	runFoldersErr    error
	deletedFolders   []string
	mu               sync.Mutex
	sessions         []sessionmanager.CreateSessionRequest
	sentMessages     []string
	sentIdleTimeouts []int
	sentFromPerson   []bool
	sentFrom         []*sessionmanager.From
	sentTagged       []string
	closedSessions   []string
	interruptedRuns  []string

	createSessionErr error
	sendMessageErr   error
	// onSendMessage, when set, runs while a message is on its way.
	onSendMessage       func()
	sendMessageCalls    int
	interruptSessionErr error
	closeSessionErr     error
	// memory serves Memory by instance URL. An instance not in it reports an empty 1Gi instance.
	memory map[string]sessionmanager.Memory
	// memoryFn, when set, replaces Memory.
	memoryFn func(ctx context.Context, target sessionmanager.Target) (sessionmanager.Memory, error)
	// unboundChecks is how many bound checks answer unbound before the instance serves its agent.
	unboundChecks, boundChecks int
}

func (m *mockSMClient) CreateSession(_ context.Context, _ sessionmanager.Target, req sessionmanager.CreateSessionRequest) error {
	if m.createSessionErr != nil {
		return m.createSessionErr
	}
	m.mu.Lock()
	m.sessions = append(m.sessions, req)
	m.mu.Unlock()
	return nil
}

func (m *mockSMClient) SendMessage(_ context.Context, _ sessionmanager.Target, _, content string, idleTimeoutSecs int, fromPerson bool, from *sessionmanager.From, opts ...sessionmanager.SendOption) error {
	payload := map[string]any{}
	for _, opt := range opts {
		opt(payload)
	}
	tagged, _ := payload["tagged"].(string)
	m.mu.Lock()
	m.sendMessageCalls++
	m.mu.Unlock()
	if m.onSendMessage != nil {
		m.onSendMessage()
	}
	if m.sendMessageErr != nil {
		return m.sendMessageErr
	}
	m.mu.Lock()
	m.sentMessages = append(m.sentMessages, content)
	m.sentIdleTimeouts = append(m.sentIdleTimeouts, idleTimeoutSecs)
	m.sentFromPerson = append(m.sentFromPerson, fromPerson)
	m.sentFrom = append(m.sentFrom, from)
	m.sentTagged = append(m.sentTagged, tagged)
	m.mu.Unlock()
	return nil
}

func (m *mockSMClient) InterruptSession(_ context.Context, _ sessionmanager.Target, runID string) error {
	if m.interruptSessionErr != nil {
		return m.interruptSessionErr
	}
	m.mu.Lock()
	m.interruptedRuns = append(m.interruptedRuns, runID)
	m.mu.Unlock()
	return nil
}

func (m *mockSMClient) CloseSession(_ context.Context, _ sessionmanager.Target, runID string) error {
	if m.closeSessionErr != nil {
		return m.closeSessionErr
	}
	m.mu.Lock()
	m.closedSessions = append(m.closedSessions, runID)
	m.mu.Unlock()
	return nil
}

func (m *mockSMClient) Sessions(context.Context, sessionmanager.Target) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.onSessions != nil {
		m.onSessions()
	}
	if m.hosted == nil && m.sessionsErr == nil {
		return nil, sessionmanager.ErrUnexpectedStatus
	}
	return m.hosted, m.sessionsErr
}

func (m *mockSMClient) RunFolders(context.Context, sessionmanager.Target) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.runFolders), m.runFoldersErr
}

func (m *mockSMClient) DeleteRunFolders(_ context.Context, _ sessionmanager.Target, runID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deletedFolders = append(m.deletedFolders, runID)
	return nil
}

func (m *mockSMClient) Bound(_ context.Context, _ sessionmanager.Target) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.boundChecks++
	return m.boundChecks > m.unboundChecks, nil
}

func (m *mockSMClient) Memory(ctx context.Context, target sessionmanager.Target) (sessionmanager.Memory, error) {
	if m.memoryFn != nil {
		return m.memoryFn(ctx, target)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if mem, ok := m.memory[target.URL]; ok {
		return mem, nil
	}
	return sessionmanager.Memory{LimitBytes: testInstanceMemory}, nil
}

// The memory.max of a mock instance, the placement watermark and the starting-run allowance.
const (
	testInstanceMemory = 1 << 30
	testWatermark      = 0.5
	testRunAllowance   = 100 << 20
)

// testAllowance is testRunAllowance as a quantity.
var testAllowance = int64(testRunAllowance)

// ── test wiring helpers ───────────────────────────────────────────────────────

func newTestService(t *testing.T) (*testServiceFacade, *mockRepository, *mockRuntime, *mockSMClient) {
	t.Helper()
	return newTestServiceWithEval(t, &allowAllEvaluator{})
}

func newTestServiceWithEval(t *testing.T, eval policy.Evaluator) (*testServiceFacade, *mockRepository, *mockRuntime, *mockSMClient) {
	t.Helper()
	repo := newMockRepository()
	rt := &mockRuntime{}
	sm := &mockSMClient{}
	logger := logging.NewLoggerWithOutput(io.Discard)
	authz := NewAuthz(eval)
	pubsub := NewPubSub()
	atSvc := NewAgentTypeService(
		repo, repo, rt, authz, pubsub, lockedTenants{},
		AgentTypeServiceConfig{
			MaxConcurrentRuns: 5,
		},
		logger,
	)
	runSvc, err := NewRunService(
		repo, repo, sm, rt, pubsub, authz, repo, rt, rt, rt, repo, repo,
		RunServiceConfig{
			DefaultEnvironmentSize: testSizes.Default,
			SandboxGuardrails:      SandboxGuardrails{ProvisionAttempts: 2, ProvisionBackoffSecs: 1, ProvisionBudgetSecs: 60},
			Brand:                  brand.MustNew("keelgate"),
			PlacementWatermark:     testWatermark,
			StartingRunAllowances:  NewStartingRunAllowances(testAllowance, testAllowance, testAllowance),
			StartingRunWindow:      10 * time.Second,
		},
		logger,
	)
	if err != nil {
		t.Fatal(err)
	}
	atSvc.SetEnvironmentLookup(repo)
	atSvc.SetCallerScopes(broadScopes)
	return &testServiceFacade{at: atSvc, run: runSvc}, repo, rt, sm
}

// testSizes are the environment sizes the test services run with.
var testSizes = EnvironmentSizes{
	Default: EnvironmentSize{CPU: "2", Memory: "4Gi", Disk: "10Gi"},
	Max:     EnvironmentSize{CPU: "8", Memory: "16Gi", Disk: "50Gi"},
}

// withTenantCtx attaches a minimal PlatformClaims to ctx so that
// tenantFromContext returns the given tenant ID. Used by the test facade to
// preserve the pre-auth method shapes (which took tenantID as a parameter)
// without requiring every test to construct PlatformClaims manually.
func withTenantCtx(ctx context.Context, tenantID string) context.Context {
	return token.WithClaims(ctx, &token.PlatformClaims{
		Keelgate: token.KeelgateClaims{TenantID: tenantID},
	})
}

// withAgentCtx injects AGENT platform claims mirroring what AuthMiddleware
// stores for an instance-exchanged agent token: principal type AGENT, the
// logical tenant, and the agent slug (surfaced both as DisplayName and as the
// agent_slug claim). Used by internal-callback handler tests.
func withAgentCtx(ctx context.Context, tenantID, slug string) context.Context {
	return token.WithClaims(ctx, &token.PlatformClaims{
		Keelgate: token.KeelgateClaims{
			PrincipalType: token.PrincipalTypeAgent,
			TenantID:      tenantID,
			DisplayName:   slug,
			Claims:        map[string]string{"agent_slug": slug, "instance_kind": "agent"},
		},
	})
}

// allowAllEvaluator is a permissive stub policy.Evaluator used in tests that
// are not exercising authorization logic. Service-level authz tests should use
// stubEvaluator (defined in authz_test.go) which lets each test configure
// allow/deny per scope.
type allowAllEvaluator struct{}

func (allowAllEvaluator) Check(context.Context, policy.CheckInput) (policy.Result, error) {
	return policy.Result{Allow: true, Reason: "allow-all"}, nil
}

func (allowAllEvaluator) Query(_ context.Context, in policy.QueryInput) ([]string, error) {
	out := make([]string, 0, len(in.Candidates))
	for _, c := range in.Candidates {
		out = append(out, c.ID)
	}
	return out, nil
}

func (allowAllEvaluator) Scopes(context.Context, policy.ScopesInput) ([]string, error) {
	return nil, nil
}

func (allowAllEvaluator) ScopesExplain(context.Context, policy.ScopesInput) (*policy.ScopesExplainResult, error) {
	return &policy.ScopesExplainResult{}, nil
}

func (allowAllEvaluator) CheckBudget(context.Context, string, policy.BudgetCheckRequest) (policy.BudgetResult, error) {
	return policy.BudgetResult{Allow: true}, nil
}

func (allowAllEvaluator) GetTenantBudget(context.Context, string) (*policy.TenantBudget, error) {
	return nil, nil
}

func (allowAllEvaluator) TenantDenied(context.Context, string) (bool, error) { return false, nil }

func (allowAllEvaluator) GetBudgetCategories(context.Context, string, string, string) ([]policy.BudgetCategory, error) {
	return nil, nil
}

func (allowAllEvaluator) GetRoleBudgets(context.Context, string, []string) ([]policy.BudgetCategory, error) {
	return nil, nil
}

func (allowAllEvaluator) ListBudgets(context.Context, string) (map[policy.BudgetKey]policy.PrincipalBudget, map[string]policy.RoleBudget, error) {
	return map[policy.BudgetKey]policy.PrincipalBudget{}, map[string]policy.RoleBudget{}, nil
}

func (allowAllEvaluator) Start(context.Context) {}

// testServiceFacade wraps AgentTypeService + RunService to expose the same method set
// as the former god-object Service, so existing service_test.go tests need no changes.
type testServiceFacade struct {
	at  *AgentTypeService
	run *RunService
}

// ── AgentType delegation ──────────────────────────────────────────────────────
//
// Facade methods auto-inject claims into ctx so existing tests do not need to
// construct PlatformClaims manually. For methods taking a request struct with
// TenantID, the request value is used; for methods taking a resource ID, the
// resource's stored tenant is read from the repository and injected.

func (f *testServiceFacade) SetAgentTypeHook(fn func()) { f.at.SetAgentTypeHook(fn) }

func (f *testServiceFacade) CreateAgentType(ctx context.Context, req CreateAgentTypeRequest) (*AgentType, error) {
	return f.at.CreateAgentType(withTenantCtx(ctx, req.TenantID), req)
}

func (f *testServiceFacade) GetAgentType(ctx context.Context, id string) (*AgentType, error) {
	return f.at.GetAgentType(f.withAgentTypeTenant(ctx, id), id)
}

func (f *testServiceFacade) ListAgentTypes(ctx context.Context, tenantID string) ([]AgentType, error) {
	return f.at.ListAgentTypes(withTenantCtx(ctx, tenantID))
}

func (f *testServiceFacade) UpdateAgentType(ctx context.Context, req UpdateAgentTypeRequest) (*AgentType, error) {
	return f.at.UpdateAgentType(f.withAgentTypeTenant(ctx, req.ID), req)
}

func (f *testServiceFacade) DeleteAgentType(ctx context.Context, id string) error {
	return f.at.DeleteAgentType(f.withAgentTypeTenant(ctx, id), id)
}

// ── Run delegation ────────────────────────────────────────────────────────────

// StartAndSchedule is startAndSchedule with the request's tenant in ctx.
func (f *testServiceFacade) StartAndSchedule(ctx context.Context, req StartRunRequest) (*Run, error) {
	return startAndSchedule(withTenantCtx(ctx, req.TenantID), f.run, req)
}

// startAndSchedule starts a run, claims it and makes one scheduler attempt on it,
// which is what a RunScheduler does on its next poll. It returns the run as stored after the attempt.
func startAndSchedule(ctx context.Context, svc *RunService, req StartRunRequest) (*Run, error) {
	run, err := svc.StartRun(ctx, req)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	claimed, err := svc.queue.ClaimPendingRuns(ctx, 100, now)
	if err != nil {
		return nil, err
	}
	for _, c := range claimed {
		svc.startClaimed(ctx, c, now)
	}
	return svc.repo.GetRun(ctx, run.ID)
}

// claimRun returns a seeded run and a claim time, as the scheduler would hold them.
func claimRun(repo *mockRepository, id string) (Run, time.Time) {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	return *repo.runs[id], time.Now()
}

func (f *testServiceFacade) GetRun(ctx context.Context, id string) (*Run, error) {
	return f.run.GetRun(f.withRunTenant(ctx, id), id)
}

func (f *testServiceFacade) GetRunWithUsage(ctx context.Context, id string) (*Run, error) {
	return f.run.GetRunWithUsage(f.withRunTenant(ctx, id), id)
}

func (f *testServiceFacade) ListRuns(ctx context.Context, tenantID, agentTypeID string) ([]Run, error) {
	var ids []string
	if agentTypeID != "" {
		ids = []string{agentTypeID}
	}
	page, err := f.run.ListRuns(withTenantCtx(ctx, tenantID), ids, RunListQuery{Limit: maxRunsLimit})
	return page.Runs, err
}

func (f *testServiceFacade) TerminateRun(ctx context.Context, id string) error {
	return f.run.TerminateRun(f.withRunTenant(ctx, id), id)
}

// withAgentTypeTenant returns ctx with claims for the agent type's stored
// tenant. Falls through with no claims if the agent type is missing — the
// service-layer call will then return ErrNotFound as expected by existing tests.
func (f *testServiceFacade) withAgentTypeTenant(ctx context.Context, id string) context.Context {
	at, err := f.at.repo.GetAgentType(ctx, id)
	if err != nil || at == nil {
		return ctx
	}
	return withTenantCtx(ctx, at.TenantID)
}

func (f *testServiceFacade) withRunTenant(ctx context.Context, id string) context.Context {
	run, err := f.run.repo.GetRun(ctx, id)
	if err != nil || run == nil {
		return ctx
	}
	return withTenantCtx(ctx, run.TenantID)
}

func (f *testServiceFacade) TransitionRunState(ctx context.Context, runID string, from, to RunState) error {
	return f.run.TransitionRunState(ctx, runID, from, to)
}

func (f *testServiceFacade) SendMessage(ctx context.Context, runID, content string) error {
	return f.run.SendMessage(f.withRunTenant(ctx, runID), runID, SendMessageRequest{Content: content})
}

func (f *testServiceFacade) InterruptRun(ctx context.Context, runID string) error {
	return f.run.InterruptRun(f.withRunTenant(ctx, runID), runID)
}

func (f *testServiceFacade) ProvisionSandbox(ctx context.Context, runID string) (Sandbox, error) {
	return f.run.ProvisionSandbox(ctx, runID, "", false)
}

func (f *testServiceFacade) PublishEvent(ctx context.Context, runID string, ev PushedEvent) error {
	return f.run.PublishEvent(ctx, runID, ev)
}

func (f *testServiceFacade) ListRunEvents(ctx context.Context, runID string, afterSeqNo int64) ([]RunEvent, error) {
	return f.run.ListRunEvents(ctx, runID, afterSeqNo)
}

func (f *testServiceFacade) SubscribeRun(runID string) (<-chan PushedEvent, func()) {
	return f.run.SubscribeRun(runID)
}

func (f *testServiceFacade) StartReaper(ctx context.Context) {
	f.run.StartReaper(ctx)
}

// seedAgentType inserts an active AgentType directly into the mock repo.
func seedAgentType(_ *testing.T, repo *mockRepository, at AgentType) AgentType {
	at.State = AgentTypeStateActive
	cp := at
	repo.agentTypes[at.ID] = &cp
	repo.slugIndex[at.TenantID+":"+at.Slug] = &cp
	return at
}

// seedRun inserts a Run directly into the mock repo. If the run's AgentTypeID
// does not yet have a corresponding AgentType in the repo, a minimal stub is
// auto-seeded so the authz layer's slug lookup succeeds. Tests that need a
// specific AgentType configuration should call seedAgentType first.
func seedRun(t *testing.T, repo *mockRepository, r Run) Run {
	if r.UpdatedAt.IsZero() {
		r.UpdatedAt = time.Now()
	}
	// A run past pending is on an instance.
	if occupies, _ := r.State.OccupiesInstance(); occupies && r.State != RunStatePending && r.InstanceID == "" {
		r.InstanceID = testInstanceID(0)
	}
	if _, ok := repo.agentTypes[r.AgentTypeID]; !ok && r.AgentTypeID != "" {
		seedAgentType(t, repo, AgentType{
			ID:       r.AgentTypeID,
			TenantID: r.TenantID,
			Slug:     "stub-" + r.AgentTypeID,
		})
	}
	cp := r
	repo.runs[r.ID] = &cp
	return r
}

func (m *mockRepository) TakeOverRow(_ context.Context, _, tenantID string, row heldRow, uid string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	at := m.agentTypes[row.id]
	if at == nil || at.TenantID != tenantID || heldAgent(*at) != row {
		return ErrConflict
	}
	at.Source, at.ResourceUID, at.ResourceGeneration = declarative.SourceDeclared, uid, 0
	return nil
}

func (m *mockRepository) ReleaseRows(_ context.Context, _, tenantID, uids string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, at := range m.agentTypes {
		if at.TenantID == tenantID && strings.HasPrefix(at.ResourceUID, uids) {
			at.Source, at.ResourceUID, at.ResourceGeneration, at.Repository = declarative.SourceAPI, "", 0, ""
		}
	}
	return nil
}
