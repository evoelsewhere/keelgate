package sessionmanager

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// keelgate-agents tries a start again after a 503 and fails the run after a 500. A harness that is slow to get ready, as
// on a busy host, is no reason to fail the run at its first attempt.
func TestCreate_ASlowStartCanBeTriedAgain(t *testing.T) {
	tests := []struct {
		name  string
		start func(t *testing.T, reg *Registry) <-chan error
	}{
		{"the whole start", func(t *testing.T, reg *Registry) <-chan error {
			reg.startLimit = 50 * time.Millisecond
			_, created := startBlocked(t, reg, "run-1")
			return created
		}},
		{"the answer to initialize", func(t *testing.T, reg *Registry) <-chan error {
			limit := acpInitializeTimeout
			acpInitializeTimeout = 50 * time.Millisecond
			t.Cleanup(func() { acpInitializeTimeout = limit })
			a := newFakeACPAgent(t)
			a.onRequest["initialize"] = func(*fakeACPAgent, json.RawMessage, json.RawMessage) {}
			return createSession(reg, "run-1", newACPRunner(testACPConfig(a, &fakeACPProfile{})))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg, _ := newRegistryFor(t, time.Minute)
			err := answer(t, tt.start(t, reg), "a slow start")

			c := &Controller{logger: reg.logger, registry: reg}
			w := httptest.NewRecorder()
			c.writeCreateError(t.Context(), w, &CreateSessionRequest{RunID: "run-1"}, err)
			if w.Code != http.StatusServiceUnavailable {
				t.Errorf("status = %d for %v, want 503", w.Code, err)
			}
			if n := reg.ActiveCount(); n != 0 {
				t.Errorf("sessions = %d, want none", n)
			}
		})
	}
}
