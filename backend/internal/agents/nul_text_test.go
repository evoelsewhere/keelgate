package agents

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// An agent that prints a binary file sends a tool result with a NUL.
const nulToolResult = `{"type":"tool_result","payload":{"content":"a\u0000b"}}`

func TestHandlePushEvent_DropsNULCharacters(t *testing.T) {
	c, repo, _, _ := newTestController(t)
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})

	w := httptest.NewRecorder()
	c.handlePushEvent(w, callbackReq(http.MethodPost, "/internal/runs/run-1/events", nulToolResult))

	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body: %s", w.Code, w.Body.String())
	}
	if got := repo.events["run-1"]; len(got) != 1 || string(got[0].Payload) != `{"content":"ab"}` {
		t.Errorf("recorded %v, want the result without the NUL", got)
	}
}

func TestPostgres_RecordsAPushedEventThatHeldANUL(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	run := Run{ID: uuid.NewString(), TenantID: tenant, AgentTypeID: at.ID, CreatedBy: "u"}
	if _, _, err := r.CreateRun(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	var ev PushedEvent
	if !api.DecodeJSON(context.Background(), callbackReq(http.MethodPost, "/", nulToolResult), httptest.NewRecorder(), logging.NewLogger(), &ev) {
		t.Fatal("the event was refused")
	}
	if _, err := r.AppendRunEvent(context.Background(), RunEvent{RunID: run.ID, EventType: ev.Type, Payload: json.RawMessage(ev.Payload)}); err != nil {
		t.Fatal(err)
	}
}
