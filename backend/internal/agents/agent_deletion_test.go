package agents

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// awaitDeletions returns once the deletions that a pass went on with are over.
func awaitDeletions(s *AgentTypeService) {
	s.finishing.Lock()
	defer s.finishing.Unlock()
}

// brokenRuntime cannot remove the instances of one agent.
type brokenRuntime struct {
	*mockRuntime
	agent string
	tries *int
}

func (r brokenRuntime) DeprovisionAgentType(ctx context.Context, at AgentType) error {
	if at.ID == r.agent {
		*r.tries++
		return errors.New("engine refused")
	}
	return r.mockRuntime.DeprovisionAgentType(ctx, at)
}

func seedDeleting(repo *mockRepository, ids ...string) {
	for _, id := range ids {
		repo.agentTypes[id] = &AgentType{ID: id, TenantID: "acme", Slug: id, State: AgentTypeStateDeleting}
	}
}

// A deletion that fails each time is tried again ever more rarely, with a line in the log for each try, and the others are finished.
func TestSyncGrants_ADeletionThatKeepsFailingIsSpacedAndStopsNoOther(t *testing.T) {
	repo := newMockRepository()
	seedDeleting(repo, "bad", "good-1", "good-2")
	tries := 0
	svc := newGrantService(repo, brokenRuntime{&mockRuntime{}, "bad", &tries})
	var log bytes.Buffer
	svc.logger = logging.NewLoggerWithOutput(&log)
	svc.SetDeletionLocker(&memoryLocks{})
	for range 5 {
		svc.syncGrants(context.Background(), repo)
		awaitDeletions(svc)
	}
	if !isGone(repo, "good-1")() || !isGone(repo, "good-2")() {
		t.Error("a deletion that fails kept another one from its end")
	}
	if lines := strings.Count(log.String(), "finish an interrupted agent deletion failed"); tries != 1 || lines != 1 {
		t.Errorf("%d tries and %d log lines in five passes, want one each", tries, lines)
	}

	retry := svc.deletionRetries.failed["bad"]
	retry.next = time.Now()
	svc.deletionRetries.failed["bad"] = retry
	svc.syncGrants(context.Background(), repo)
	awaitDeletions(svc)
	if wait := time.Until(svc.deletionRetries.failed["bad"].next); tries != 2 || wait < 3*time.Minute || wait > 4*time.Minute {
		t.Errorf("%d tries, next in %s; want a second one and then four minutes", tries, wait)
	}
}

func TestDeletionRetries_WaitGrowsToAnHourAndAFinishedOneIsForgotten(t *testing.T) {
	var r deletionRetries
	now := time.Now()
	r.due(nil, now)
	for i, want := range []time.Duration{2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 32 * time.Minute, time.Hour, time.Hour, time.Hour} {
		if tries, wait := r.fail("a", now); tries != i+1 || wait != want {
			t.Errorf("try %d waits %s, want try %d and %s", tries, wait, i+1, want)
		}
	}
	agent := []AgentType{{ID: "a"}}
	if len(r.due(agent, now.Add(59*time.Minute))) != 0 || len(r.due(agent, now.Add(time.Hour))) != 1 {
		t.Error("want the next try after an hour and not before")
	}
	if r.due(nil, now); len(r.failed) != 0 {
		t.Error("an agent that is gone is still remembered")
	}
}

// A deletion that hangs holds up neither the pass nor the grants of the other agents.
func TestSyncGrants_ADeletionThatHangsDoesNotHoldUpThePass(t *testing.T) {
	repo := newMockRepository()
	seedGrantAgent(repo)
	seedDeleting(repo, "slow")
	release := make(chan struct{})
	rt := &grantRuntime{mockRuntime: &mockRuntime{onDeprovision: func() { <-release }}}
	svc := newGrantService(repo, rt)
	svc.SetDeletionLocker(&memoryLocks{})
	passes := make(chan struct{})
	go func() {
		defer close(passes)
		for range 2 {
			svc.syncGrants(context.Background(), repo)
		}
	}()
	select {
	case <-passes:
	case <-time.After(5 * time.Second):
		t.Error("the pass waits for the deletion")
	}
	if writes := rt.written(); len(writes) == 0 {
		t.Error("the grant of the other agent was not written")
	}
	close(release)
	awaitDeletions(svc)
	if !isGone(repo, "slow")() {
		t.Error("the deletion did not finish")
	}
}

// Deletions that wait for a slot hold no database connection.
func TestWithDeletionLock_BoundsTheDeletionsThatRun(t *testing.T) {
	svc := newGrantService(newMockRepository(), &mockRuntime{})
	svc.SetDeletionLocker(&memoryLocks{})
	for range deletionSlots {
		svc.deletionSlots <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := svc.withDeletionLock(ctx, "at-1", func(context.Context) error { t.Error("ran without a slot"); return nil })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want it to wait for a slot", err)
	}
}
