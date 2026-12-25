package agents

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// memoryLocks are the locks that the processes of a test share.
type memoryLocks struct {
	mu   sync.Mutex
	held map[string]bool
}

func (l *memoryLocks) TryLock(ctx context.Context, key string) (context.Context, func(), bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held[key] {
		return nil, nil, false, nil
	}
	if l.held == nil {
		l.held = map[string]bool{}
	}
	l.held[key] = true
	return ctx, func() { l.mu.Lock(); defer l.mu.Unlock(); delete(l.held, key) }, true, nil
}

func isGone(repo AgentTypeRepository, id string) func() bool {
	return func() bool {
		_, err := repo.GetAgentType(context.Background(), id)
		return errors.Is(err, ErrNotFound)
	}
}

func TestSyncGrants_FinishesADeletionThatARestartInterrupted(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	svc.at.SetDeletionLocker(&memoryLocks{})
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})
	repo.agentTypes[at.ID].State = AgentTypeStateDeleting

	svc.at.syncGrants(context.Background(), repo)

	waitFor(t, 5*time.Second, isGone(repo, at.ID))
	if run, err := repo.GetRun(context.Background(), "run-1"); err != nil || run.State != RunStateFailed {
		t.Errorf("run = %+v, %v; want it ended", run, err)
	}
	if _, err := repo.GetAgentTypeBySlug(context.Background(), "t-1", "bot"); !errors.Is(err, ErrNotFound) {
		t.Errorf("slug: %v, want it free", err)
	}
	if len(rt.deprovisionedAgentTypes) != 1 {
		t.Errorf("deprovisioned %v, want the agent once", rt.deprovisionedAgentTypes)
	}
}

// The deletion of a request goes on for as long as it needs. The pass leaves it alone, in the same process and in another.
func TestSyncGrants_LeavesARunningDeletionAlone(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	other := &mockRuntime{}
	second := newGrantService(repo, other)
	locks := &memoryLocks{}
	svc.at.SetDeletionLocker(locks)
	second.SetDeletionLocker(locks)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	stopping, release := make(chan struct{}), make(chan struct{})
	rt.onDeprovision = func() { close(stopping); <-release }
	deleted := make(chan error, 1)
	go func() { deleted <- svc.DeleteAgentType(withTenantCtx(context.Background(), "t-1"), at.ID) }()
	<-stopping

	for _, s := range []*AgentTypeService{svc.at, second} {
		s.syncGrants(context.Background(), repo)
		awaitDeletions(s)
	}
	if err := svc.DeleteAgentType(withTenantCtx(context.Background(), "t-1"), at.ID); !errors.Is(err, errDeletionRuns) {
		t.Errorf("second delete = %v, want that one runs", err)
	}
	if isGone(repo, at.ID)() || len(other.deprovisionedAgentTypes) != 0 {
		t.Error("the pass went on with a deletion that a request was making")
	}
	close(release)
	if err := <-deleted; err != nil {
		t.Errorf("DeleteAgentType: %v", err)
	}
	if !isGone(repo, at.ID)() || len(rt.deprovisionedAgentTypes) != 1 {
		t.Errorf("gone %v, deprovisioned %v; want the request to have deleted the agent", isGone(repo, at.ID)(), rt.deprovisionedAgentTypes)
	}
}

// A second click while the agent is being deleted says so, and does not claim that there is no such agent.
func TestDeleteAgentType_WhileItIsBeingDeletedIsAConflict(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	locks := &memoryLocks{held: map[string]bool{deletionLockKey("at-1"): true}}
	svc.at.SetDeletionLocker(locks)
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	c := &Controller{agentTypes: svc.at, logger: svc.at.logger}
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/agent-types/at-1", http.NoBody).WithContext(withTenantCtx(context.Background(), "t-1"))
	req.SetPathValue("id", "at-1")
	rec := httptest.NewRecorder()

	c.handleDeleteAgentType(rec, req)

	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "being deleted") {
		t.Errorf("answer %d %s, want 409 that says it is being deleted", rec.Code, rec.Body)
	}
}
