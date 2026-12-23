package agents

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"syscall"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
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

// targetSM fails every session creation and records where each was asked for.
type targetSM struct {
	*mockSMClient
	err     error
	targets []string
}

func (s *targetSM) CreateSession(_ context.Context, target sessionmanager.Target, _ sessionmanager.CreateSessionRequest) error {
	s.targets = append(s.targets, target.URL)
	return s.err
}

// A session that could not be closed may still be live, so the run is not started on another instance. A request
// that never reached the instance made no session, and nor did one the instance refused.
func TestStartClaimed_NoSecondInstanceAfterAnUnclosedSession(t *testing.T) {
	timedOut := &url.Error{Op: "Post", URL: "http://10.0.0.1:8090/session", Err: context.DeadlineExceeded}
	refused := &url.Error{Op: "Post", URL: "http://10.0.0.1:8090/session",
		Err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}}
	for _, tc := range []struct {
		name     string
		err      error
		closeErr error
		wantSame bool
	}{
		{"the answer timed out", timedOut, errors.New("unreachable"), true},
		{"the connection was reset", &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}, errors.New("unreachable"), true},
		{"the connection was refused", refused, errors.New("unreachable"), false},
		{"the instance answered 503", unavailable(), errors.New("unreachable"), false},
		{"the session was closed", timedOut, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, repo, rt, sm := schedulerService(t)
			rt.readyInstances = 2
			rt.config = agentConfigHash(*repo.agentTypes["at-1"])
			sm.closeSessionErr = tc.closeErr
			target := &targetSM{mockSMClient: sm, err: tc.err}
			f.run.sm = target
			run := attemptWhilePending(t, f, repo, 1)
			// A roll makes the second instance the one new runs go to.
			rt.oldInstances = []int{0}

			claimed, claimedAt := claimRun(repo, run.ID)
			f.run.startClaimed(context.Background(), claimed, claimedAt)

			if len(target.targets) != 2 {
				t.Fatalf("creations = %v, want 2", target.targets)
			}
			if same := target.targets[0] == target.targets[1]; same != tc.wantSame {
				t.Errorf("creations = %v, want the same instance: %v", target.targets, tc.wantSame)
			}
		})
	}
}

func TestStartCandidates(t *testing.T) {
	two := agentInstances{Live: []agentInstance{{ID: "inst-0"}, {ID: "inst-1"}}, Finished: []string{"inst-3"}}
	for _, tc := range []struct {
		name    string
		start   string
		addrErr error
		want    int
		wantErr error
	}{
		{name: "no instance holds a session", want: 2},
		{name: "a listed instance is the only one", start: "inst-1", want: 1},
		{name: "a finished instance holds nothing", start: "inst-3", want: 2},
		{name: "a removed instance holds nothing", start: "inst-2", addrErr: dockerruntime.ErrNoRecord, want: 2},
		{name: "a draining instance keeps the run waiting", start: "inst-2", wantErr: errStartInstanceDraining},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, rt, _ := schedulerService(t)
			rt.addrErr = tc.addrErr

			got, err := f.run.startCandidates(context.Background(), Run{StartInstance: tc.start}, two)

			if !errors.Is(err, tc.wantErr) || len(got.Live) != tc.want {
				t.Errorf("candidates = %d, err = %v, want %d and %v", len(got.Live), err, tc.want, tc.wantErr)
			}
		})
	}
}
