package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestCreate_ClosesARunnerThatGetsNoSession(t *testing.T) {
	tests := []struct {
		name         string
		arrange      func(t *testing.T, reg *Registry, a *fakeACPAgent) context.Context
		wantSentinel error
	}{
		{"the run has a session", func(t *testing.T, reg *Registry, _ *fakeACPAgent) context.Context {
			if err := reg.Create(t.Context(), SessionConfig{RunID: "run-1", Runner: newScriptRunner()}); err != nil {
				t.Fatalf("first Create: %v", err)
			}
			return t.Context()
		}, ErrSessionExists},
		{"the instance is draining", func(t *testing.T, reg *Registry, _ *fakeACPAgent) context.Context {
			reg.Drain(t.Context(), time.Millisecond)
			return t.Context()
		}, ErrDraining},
		{"the run's folders are being deleted", func(t *testing.T, reg *Registry, _ *fakeACPAgent) context.Context {
			reg.deleting["run-1"] = true
			return t.Context()
		}, ErrStartAborted},
		{"the request ends while another start runs", func(t *testing.T, reg *Registry, _ *fakeACPAgent) context.Context {
			first, created := startBlocked(t, reg, "run-1")
			t.Cleanup(func() { close(first.startGate); <-created })
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			return ctx
		}, context.Canceled},
		{"the harness refuses the session", func(t *testing.T, _ *Registry, a *fakeACPAgent) context.Context {
			a.onRequest["session/new"] = func(a *fakeACPAgent, id, _ json.RawMessage) { a.respondErr(id, -32603, "no") }
			return t.Context()
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg, _ := newRegistryFor(t, time.Minute)
			a := newFakeACPAgent(t)
			ctx := tt.arrange(t, reg, a)
			r := newACPRunner(testACPConfig(a, &fakeACPProfile{}))

			err := reg.Create(ctx, SessionConfig{RunID: "run-1", Runner: r})

			if err == nil || tt.wantSentinel != nil && !errors.Is(err, tt.wantSentinel) {
				t.Fatalf("Create = %v, want %v", err, tt.wantSentinel)
			}
			select {
			case ev, open := <-r.Events():
				if open {
					t.Fatalf("event %s from a runner with no session", ev.Type)
				}
			case <-time.After(time.Second):
				t.Error("the runner of the refused create was not closed")
			}
		})
	}
}
