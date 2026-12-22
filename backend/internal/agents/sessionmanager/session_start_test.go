package sessionmanager

import (
	"context"
	"errors"
	"testing"
	"time"
)

// startBlocked creates a session of runID whose runner stays in Start until its startGate closes. It returns once
// Start is entered, with the channel Create answers on.
func startBlocked(t *testing.T, reg *Registry, runID string) (*scriptRunner, <-chan error) {
	t.Helper()
	r := newScriptRunner()
	r.startGate, r.starting = make(chan struct{}), make(chan struct{})
	result := createSession(reg, runID, r)
	select {
	case <-r.starting:
	case <-time.After(time.Second):
		t.Fatalf("the runner of %s was not started", runID)
	}
	return r, result
}

func createSession(reg *Registry, runID string, r Runner) <-chan error {
	result := make(chan error, 1)
	go func() { result <- reg.Create(context.Background(), SessionConfig{RunID: runID, Runner: r}) }()
	return result
}

func answer(t *testing.T, result <-chan error, what string) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(time.Second):
		t.Fatalf("%s did not return", what)
		return nil
	}
}

func TestSend_DoesNotWaitForAnotherRunsStart(t *testing.T) {
	reg, _, _ := startScripted(t, time.Minute)
	slow, created := startBlocked(t, reg, "run-2")

	sent := make(chan error, 1)
	go func() { sent <- reg.Send(context.Background(), "run-1", "", "hello") }()

	if err := answer(t, sent, "a message to run-1 while run-2 starts"); err != nil {
		t.Errorf("Send: %v", err)
	}
	close(slow.startGate)
	if err := answer(t, created, "the start of run-2"); err != nil {
		t.Errorf("Create: %v", err)
	}
}

func TestClose_StopsASessionThatIsStarting(t *testing.T) {
	reg, _ := newRegistryFor(t, time.Minute)
	_, created := startBlocked(t, reg, "run-1")

	closed := make(chan error, 1)
	go func() { closed <- reg.Close(context.Background(), "run-1") }()

	if err := answer(t, closed, "the close of a starting session"); err != nil {
		t.Errorf("Close: %v", err)
	}
	if err := answer(t, created, "the start"); !errors.Is(err, ErrStartAborted) {
		t.Errorf("Create = %v, want ErrStartAborted", err)
	}
	if n := reg.ActiveCount(); n != 0 {
		t.Errorf("sessions = %d, want none", n)
	}
}

func TestCreate_ASecondStartWaitsForTheFirst(t *testing.T) {
	tests := []struct {
		name       string
		firstErr   error
		wantSecond error
		wantStarts int32
	}{
		{name: "the first succeeds", wantSecond: ErrSessionExists, wantStarts: 0},
		{name: "the first fails", firstErr: errors.New("no model"), wantStarts: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg, _ := newRegistryFor(t, time.Minute)
			first, created := startBlocked(t, reg, "run-1")
			first.startErr = tt.firstErr
			second := newScriptRunner()
			again := createSession(reg, "run-1", second)
			select {
			case err := <-again:
				t.Fatalf("the second start answered %v while the first was in progress", err)
			case <-time.After(50 * time.Millisecond):
			}

			close(first.startGate)

			if err := answer(t, created, "the first start"); !errors.Is(err, tt.firstErr) {
				t.Errorf("first Create = %v, want %v", err, tt.firstErr)
			}
			if err := answer(t, again, "the second start"); !errors.Is(err, tt.wantSecond) {
				t.Errorf("second Create = %v, want %v", err, tt.wantSecond)
			}
			if got := second.started.Load(); got != tt.wantStarts {
				t.Errorf("the second runner started %d times, want %d", got, tt.wantStarts)
			}
		})
	}
}

func TestDrain_WaitsForASessionThatIsStartingAndCloseAllEndsIt(t *testing.T) {
	reg, _ := newRegistryFor(t, time.Minute)
	_, created := startBlocked(t, reg, "run-1")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	reg.Drain(ctx, 5*time.Millisecond)
	if ctx.Err() == nil {
		t.Fatal("the drain ended while a session was starting")
	}
	reg.CloseAll(context.Background())

	if err := answer(t, created, "the start"); !errors.Is(err, ErrStartAborted) {
		t.Errorf("Create = %v, want ErrStartAborted", err)
	}
	if n := reg.ActiveCount(); n != 0 {
		t.Errorf("sessions = %d, want none", n)
	}
}

func TestCreate_AStartThatNeverBecomesReadyFails(t *testing.T) {
	reg, _ := newRegistryFor(t, time.Minute)
	reg.startLimit = 50 * time.Millisecond
	_, created := startBlocked(t, reg, "run-1")

	if err := answer(t, created, "a start past its limit"); err == nil || errors.Is(err, ErrStartAborted) {
		t.Errorf("Create = %v, want the start to fail", err)
	}
	if n := reg.ActiveCount(); n != 0 {
		t.Errorf("sessions = %d, want none", n)
	}
}

func TestRelieveMemory_EndsASessionThatIsStarting(t *testing.T) {
	reg, _ := newRegistryFor(t, time.Minute)
	_, created := startBlocked(t, reg, "run-1")

	reg.relieveMemory(context.Background(), &memorySequence{reports: []MemoryReport{
		{WorkingSetBytes: 95, LimitBytes: 100}, {WorkingSetBytes: 10, LimitBytes: 100},
	}}, 0.90)

	if err := answer(t, created, "the start"); !errors.Is(err, ErrStartAborted) {
		t.Errorf("Create = %v, want ErrStartAborted", err)
	}
}
