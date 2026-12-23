package agents

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
)

// unavailableSM refuses every session with a retryable error and keeps the deadline each creation was given.
type unavailableSM struct {
	*mockSMClient
	err       error
	deadlines []time.Duration
}

func (s *unavailableSM) CreateSession(ctx context.Context, _ sessionmanager.Target, _ sessionmanager.CreateSessionRequest) error {
	if deadline, ok := ctx.Deadline(); ok {
		s.deadlines = append(s.deadlines, time.Until(deadline))
	}
	return s.err
}

func unavailable() error {
	return &sessionmanager.StatusError{StatusCode: 503, Err: fmt.Errorf("%w: status 503", sessionmanager.ErrUnexpectedStatus)}
}

// attemptWhilePending makes attempts on the run until it leaves pending, at most limit of them.
func attemptWhilePending(t *testing.T, f *testServiceFacade, repo *mockRepository, limit int) *Run {
	t.Helper()
	run, err := f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1"})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	for range limit {
		claimed, claimedAt := claimRun(repo, run.ID)
		if claimed.State != RunStatePending {
			break
		}
		f.run.startClaimed(context.Background(), claimed, claimedAt)
	}
	stored, err := repo.GetRun(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	return stored
}

func TestStartClaimed_FailsARunThatKeepsFailingRetryably(t *testing.T) {
	f, repo, _, sm := schedulerService(t)
	f.run.sm = &unavailableSM{mockSMClient: sm, err: unavailable()}

	run := attemptWhilePending(t, f, repo, 100)

	if run.State != RunStateFailed {
		t.Fatalf("state = %s, want failed", run.State)
	}
	errs := runErrors(t, repo, run.ID)
	if len(errs) != 1 || errs[0]["message"] == "" {
		t.Fatalf("run errors = %v, want one with a reason", errs)
	}
}

func TestStartClaimed_SessionCreationHasItsOwnLimit(t *testing.T) {
	f, repo, _, sm := schedulerService(t)
	slow := &unavailableSM{mockSMClient: sm, err: unavailable()}
	f.run.sm = slow
	run, err := f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1"})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	claimed, claimedAt := claimRun(repo, run.ID)
	ctx, cancel := context.WithTimeout(context.Background(), startAttemptTimeout)
	defer cancel()

	f.run.startClaimed(ctx, claimed, claimedAt)

	// session-manager gives a start five minutes, and answers after it.
	if len(slow.deadlines) != 1 || slow.deadlines[0] <= 5*time.Minute {
		t.Fatalf("creation deadlines = %v, want over 5m", slow.deadlines)
	}
}

func TestStartClaimed_BackoffGrowsToItsCap(t *testing.T) {
	f, repo, _, sm := schedulerService(t)
	f.run.sm = &unavailableSM{mockSMClient: sm, err: unavailable()}
	before := time.Now()

	attemptWhilePending(t, f, repo, 100)

	if len(repo.notBefore) != startFailureBudget-1 {
		t.Fatalf("retries = %d, want %d", len(repo.notBefore), startFailureBudget-1)
	}
	var last time.Duration
	for i, at := range repo.notBefore {
		wait := at.Sub(before).Round(time.Second)
		if wait < last || wait > startBackoffCap+time.Second {
			t.Errorf("wait %d = %s after %s, want growing up to %s", i+1, wait, last, startBackoffCap)
		}
		last = wait
	}
	if last < startBackoffCap {
		t.Errorf("last wait = %s, want %s", last, startBackoffCap)
	}
}

func TestStartClaimed_WaitingForCapacityIsNotAFailure(t *testing.T) {
	f, repo, _, sm := schedulerService(t)
	sm.memory = fullInstances(0)

	run := attemptWhilePending(t, f, repo, 3*startFailureBudget)

	if run.State != RunStatePending || run.StartFailures != 0 || len(repo.notBefore) != 0 {
		t.Errorf("state = %s, failures = %d, want a run that waits uncounted", run.State, run.StartFailures)
	}
}

// waitingSM creates a session only once its context ends, as a slow instance does.
type waitingSM struct {
	*mockSMClient
	entered chan struct{}
}

func (s *waitingSM) CreateSession(ctx context.Context, _ sessionmanager.Target, _ sessionmanager.CreateSessionRequest) error {
	close(s.entered)
	<-ctx.Done()
	return ctx.Err()
}

// A shutdown cuts a long session creation short and does not count it against the run.
func TestStartClaimed_ShutdownReturnsASlowStartToTheQueue(t *testing.T) {
	grace := createStopGrace
	createStopGrace = 10 * time.Millisecond
	t.Cleanup(func() { createStopGrace = grace })
	f, repo, _, sm := schedulerService(t)
	slow := &waitingSM{mockSMClient: sm, entered: make(chan struct{})}
	f.run.sm = slow
	stopping := make(chan struct{})
	f.run.stopping = stopping
	run, err := f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1"})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	claimed, claimedAt := claimRun(repo, run.ID)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.run.startClaimed(context.Background(), claimed, claimedAt)
	}()

	<-slow.entered
	close(stopping)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the attempt did not end with the scheduler")
	}

	stored, err := repo.GetRun(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if stored.State != RunStatePending || stored.StartFailures != 0 || len(sm.closedSessions) != 1 {
		t.Errorf("state = %s, failures = %d, closed = %d, want pending, 0 and 1",
			stored.State, stored.StartFailures, len(sm.closedSessions))
	}
}
