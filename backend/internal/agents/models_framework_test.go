package agents

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

func TestAgentFrameworkConstantsAreSupported(t *testing.T) {
	for _, f := range []AgentFramework{AgentFrameworkClaudeCode, AgentFrameworkCodex, AgentFrameworkEvo} {
		if !harnesses.Valid(string(f)) {
			t.Errorf("constant %q is not in the harness list", f)
		}
	}
}

func TestCreateAgentType_RejectsUnsupportedFramework(t *testing.T) {
	svc, _, _, _ := newTestService(t)
	_, err := svc.CreateAgentType(context.Background(), CreateAgentTypeRequest{
		TenantID: "t-1", Name: "Bot", Slug: "bot", Framework: "bogus",
	})
	if !errors.Is(err, ErrInvalidFramework) {
		t.Fatalf("expected ErrInvalidFramework, got %v", err)
	}
	for _, id := range harnesses.IDs() {
		if !strings.Contains(err.Error(), id) {
			t.Errorf("error %q does not list %q", err, id)
		}
	}
}

func TestUpdateAgentType_FrameworkValidation(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", Framework: AgentFrameworkClaudeCode})

	for _, bad := range []AgentFramework{"bogus", ""} {
		f := bad
		_, err := svc.UpdateAgentType(context.Background(), UpdateAgentTypeRequest{ID: "at-1", Framework: &f})
		if !errors.Is(err, ErrInvalidFramework) {
			t.Errorf("framework %q: expected ErrInvalidFramework, got %v", bad, err)
		}
	}
	name := "Renamed"
	at, err := svc.UpdateAgentType(context.Background(), UpdateAgentTypeRequest{ID: "at-1", Name: &name})
	if err != nil {
		t.Fatalf("update without framework: %v", err)
	}
	if at.Framework != AgentFrameworkClaudeCode {
		t.Errorf("framework changed to %q", at.Framework)
	}
}

// A stored framework that this version does not know, as one a later version removed: the agent is read and listed as
// it is, a start says what is wrong and leaves no run, and another framework puts it right.
func TestStoredUnsupportedFramework(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t1", Slug: "bot", Framework: "bogus", MaxConcurrentRuns: 5})
	seedAgentType(t, repo, AgentType{ID: "at-2", TenantID: "t1", Slug: "other", Framework: AgentFrameworkCodex, MaxConcurrentRuns: 5})

	if at, err := svc.GetAgentType(startCtx(), "at-1"); err != nil || at.Framework != "bogus" {
		t.Errorf("GetAgentType = %+v, %v", at, err)
	}
	_, err := svc.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1"})
	if !errors.Is(err, ErrInvalidFramework) || len(repo.runs) != 0 {
		t.Fatalf("StartRun = %v with %d runs, want ErrInvalidFramework and none", err, len(repo.runs))
	}
	apiErr, logged := startRunError(err)
	if apiErr.StatusCode != http.StatusBadRequest || logged != nil || !strings.Contains(apiErr.Message, `"bogus"`) || !strings.Contains(apiErr.Message, "codex") {
		t.Errorf("answer = %+v, logged %v; want a 400 that names the framework and the supported ones", apiErr, logged)
	}
	if _, err = svc.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-2"}); err != nil {
		t.Errorf("the other agent does not start: %v", err)
	}

	name, codex := "Renamed", AgentFrameworkCodex
	if at, updateErr := svc.UpdateAgentType(startCtx(), UpdateAgentTypeRequest{ID: "at-1", Name: &name}); updateErr != nil || at.Framework != "bogus" {
		t.Errorf("rename = %+v, %v", at, updateErr)
	}
	if _, err = svc.UpdateAgentType(startCtx(), UpdateAgentTypeRequest{ID: "at-1", Framework: &codex}); err != nil {
		t.Fatalf("choose another framework: %v", err)
	}
	if _, err = svc.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1"}); err != nil {
		t.Errorf("start with the new framework: %v", err)
	}
}

func TestHandleCreateAgentType_UnsupportedFramework(t *testing.T) {
	c, _, _, _ := newTestController(t)
	w := postJSON(t, c.handleCreateAgentType, map[string]any{
		"name": "Bot", "slug": "bot", "model_id": "anthropic/claude-sonnet-5", "framework": "bogus",
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "codex") {
		t.Errorf("body does not list supported values: %s", w.Body.String())
	}
}
