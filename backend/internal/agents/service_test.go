package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// waitFor polls check every 5 ms until it returns true or the timeout elapses.
func waitFor(t *testing.T, timeout time.Duration, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition not met within %v", timeout)
}

// ── CreateAgentType ───────────────────────────────────────────────────────────

func TestCreateAgentType_HappyPath(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	ctx := context.Background()

	at, err := svc.CreateAgentType(ctx, CreateAgentTypeRequest{
		TenantID: "t-1",
		Name:     "My Bot",
		Slug:     "my-bot",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// CreateAgentType returns immediately with provisioning state.
	if at.State != AgentTypeStateProvisioning {
		t.Errorf("returned state = %q, want provisioning", at.State)
	}
	if at.ID == "" {
		t.Error("ID must be set")
	}

	// Background goroutine transitions to active.
	waitFor(t, time.Second, func() bool {
		stored, _ := repo.GetAgentType(ctx, at.ID)
		return stored != nil && stored.State == AgentTypeStateActive
	})
	rt.mu.Lock()
	provisioned := len(rt.provisionedAgentTypes)
	rt.mu.Unlock()
	if provisioned != 1 {
		t.Errorf("expected 1 provision call, got %d", provisioned)
	}
}

func TestDeriveInferenceScopes(t *testing.T) {
	cases := map[string][]string{
		"anthropic/claude-sonnet-4-6": {"inference:invoke", "inference:anthropic:claude-sonnet-4-6:use"},
		"":                            {"inference:invoke"},
		"bare":                        {"inference:invoke"},
		"too/many/parts":              {"inference:invoke"},
	}
	for model, want := range cases {
		if got := deriveInferenceScopes(model); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("deriveInferenceScopes(%q) = %v, want %v", model, got, want)
		}
	}
}

func TestReconcileInferenceScopes_SwapsModelScope(t *testing.T) {
	old := "anthropic/claude-sonnet-4-6"
	prior := append([]string{"connection:github:contents:read"}, deriveInferenceScopes(old)...)
	next := "google/gemini-flash"
	got := reconcileInferenceScopes(prior, &next)
	want := []string{"connection:github:contents:read", "inference:invoke", "inference:google:gemini-flash:use"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("reconcileInferenceScopes swapped wrong: got %v, want %v", got, want)
	}
}

func TestMCPToolScopes(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"none", nil, nil},
		{"one tool derives the coarse gate", []string{"mcp:keelgate:agents:list:use"}, []string{"mcp:keelgate:agents:list:use", "mcp:invoke"}},
		{"many tools, one gate", []string{"mcp:keelgate:agents:list:use", "mcp:keelgate:models:list:use"}, []string{"mcp:keelgate:agents:list:use", "mcp:keelgate:models:list:use", "mcp:invoke"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := AgentType{MCPTools: tc.in}.MCPToolScopes()
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("MCPToolScopes(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// Each assigned bundle compiles to its use scope in the agent's grant.
func TestBundleScopes(t *testing.T) {
	at := AgentType{GrantScopes: []string{"agents:types:read"}, Bundles: []string{"docs", "review"}}
	want := []string{"skills:bundle:docs:use", "skills:bundle:review:use"}
	if got := at.BundleScopes(); !slices.Equal(got, want) {
		t.Errorf("BundleScopes = %v, want %v", got, want)
	}
	if got := at.EffectiveGrantScopes(); !slices.Equal(got, append([]string{"agents:types:read"}, want...)) {
		t.Errorf("EffectiveGrantScopes = %v, want the grant scopes then the bundle scopes", got)
	}
}

func TestCreateAgentType_DerivesInferenceScopesFromModel(t *testing.T) {
	svc, _, _, _ := newTestService(t)
	model := "anthropic/claude-sonnet-4-6"
	at, err := svc.CreateAgentType(context.Background(), CreateAgentTypeRequest{
		TenantID: "t-1", Name: "Bot", Slug: "bot", ModelID: &model,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "inference:invoke,inference:anthropic:claude-sonnet-4-6:use"
	if strings.Join(at.GrantScopes, ",") != want {
		t.Errorf("derived grant_scopes = %v, want [%s]", at.GrantScopes, want)
	}
}

func TestCreateAgentType_ExplicitInferenceScopeSuppressesDerivation(t *testing.T) {
	svc, _, _, _ := newTestService(t)
	model := "anthropic/claude-sonnet-4-6"
	at, err := svc.CreateAgentType(context.Background(), CreateAgentTypeRequest{
		TenantID: "t-1", Name: "Bot", Slug: "bot", ModelID: &model,
		GrantScopes: []string{"inference:anthropic:use"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Join(at.GrantScopes, ",") != "inference:anthropic:use" {
		t.Errorf("explicit inference scope should suppress derivation; got %v", at.GrantScopes)
	}
}

func TestCreateAgentType_DefaultsFrameworkAndMaxRuns(t *testing.T) {
	svc, _, _, _ := newTestService(t)

	at, err := svc.CreateAgentType(context.Background(), CreateAgentTypeRequest{
		TenantID: "t-1",
		Name:     "Bot",
		Slug:     "bot",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if at.Framework != AgentFrameworkClaudeCode {
		t.Errorf("framework = %q, want claude-code", at.Framework)
	}
	if at.MaxConcurrentRuns != 5 {
		t.Errorf("MaxConcurrentRuns = %d, want 5 (from AgentTypeServiceConfig)", at.MaxConcurrentRuns)
	}
}

func TestCreateAgentType_PreservesExplicitFrameworkAndMaxRuns(t *testing.T) {
	svc, _, _, _ := newTestService(t)

	at, err := svc.CreateAgentType(context.Background(), CreateAgentTypeRequest{
		TenantID:          "t-1",
		Name:              "Codex Bot",
		Slug:              "codex-bot",
		Framework:         AgentFrameworkCodex,
		MaxConcurrentRuns: 2,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if at.Framework != AgentFrameworkCodex {
		t.Errorf("framework = %q, want codex", at.Framework)
	}
	if at.MaxConcurrentRuns != 2 {
		t.Errorf("MaxConcurrentRuns = %d, want 2", at.MaxConcurrentRuns)
	}
}

func TestCreateAgentType_SlugTaken(t *testing.T) {
	svc, _, _, _ := newTestService(t)
	ctx := context.Background()

	req := CreateAgentTypeRequest{TenantID: "t-1", Name: "Bot", Slug: "dup"}
	if _, err := svc.CreateAgentType(ctx, req); err != nil {
		t.Fatalf("first create: %v", err)
	}
	_, err := svc.CreateAgentType(ctx, req)
	if !errors.Is(err, ErrSlugTaken) {
		t.Errorf("expected ErrSlugTaken, got %v", err)
	}
}

func TestCreateAgentType_RuntimeFailure(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	rt.provisionAgentTypeErr = errors.New("docker engine unavailable")

	ctx := context.Background()
	at, err := svc.CreateAgentType(ctx, CreateAgentTypeRequest{
		TenantID: "t-1", Name: "Bot", Slug: "bot",
	})
	// Provisioning is async: CreateAgentType now succeeds immediately.
	if err != nil {
		t.Fatalf("unexpected error from CreateAgentType: %v", err)
	}
	// Background goroutine should delete the record on a provisioning failure.
	waitFor(t, time.Second, func() bool {
		_, err := repo.GetAgentType(ctx, at.ID)
		return errors.Is(err, ErrNotFound)
	})
}

// TestCreateAgentType_RuntimeFailure_DeprovisionCalled asserts that an async
// provisioning failure triggers DeprovisionAgentType so a grant already
// written is cleaned up, not just the DB row.
func TestCreateAgentType_RuntimeFailure_DeprovisionCalled(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	rt.provisionAgentTypeErr = errors.New("late-step failure (e.g. agent grant)")

	ctx := context.Background()
	at, err := svc.CreateAgentType(ctx, CreateAgentTypeRequest{
		TenantID: "t-1", Name: "Bot", Slug: "bot",
	})
	if err != nil {
		t.Fatalf("unexpected error from CreateAgentType: %v", err)
	}

	// Wait for the background goroutine to run the rollback path.
	waitFor(t, time.Second, func() bool {
		_, err := repo.GetAgentType(ctx, at.ID)
		return errors.Is(err, ErrNotFound)
	})

	// DeprovisionAgentType must have been invoked on the same agent type.
	rt.mu.Lock()
	deprovisioned := append([]string(nil), rt.deprovisionedAgentTypes...)
	rt.mu.Unlock()
	if len(deprovisioned) != 1 || deprovisioned[0] != at.ID {
		t.Errorf("expected DeprovisionAgentType to be called once for %s, got %v", at.ID, deprovisioned)
	}
}

func TestCreateAgentType_FiresHook(t *testing.T) {
	svc, _, _, _ := newTestService(t)

	var mu sync.Mutex
	called := 0
	svc.SetAgentTypeHook(func() {
		mu.Lock()
		called++
		mu.Unlock()
	})

	if _, err := svc.CreateAgentType(context.Background(), CreateAgentTypeRequest{
		TenantID: "t-1", Name: "Bot", Slug: "bot",
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// The hook fires on create and again when background provisioning finishes.
	waitFor(t, time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return called == 2
	})
}

// ── DeleteAgentType ───────────────────────────────────────────────────────────

func TestDeleteAgentType_HappyPath(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)

	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})

	called := 0
	svc.SetAgentTypeHook(func() { called++ })

	if err := svc.DeleteAgentType(context.Background(), at.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rt.deprovisionedAgentTypes) != 1 {
		t.Errorf("expected 1 deprovision call, got %d", len(rt.deprovisionedAgentTypes))
	}
	if _, err := repo.GetAgentType(context.Background(), at.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted agent type should 404, got err=%v", err)
	}
	if got, err := repo.GetAgentTypeWithDeleted(context.Background(), at.ID); err != nil || got.State != AgentTypeStateDeleted {
		t.Errorf("deleted agent type = %+v, %v; want the row kept in state deleted", got, err)
	}
	if called != 1 {
		t.Errorf("hook called %d times, want 1", called)
	}
}

// The move to deleting and the deprovision each hold the agent lock, which a scaler or wake bind takes, so no
// instance is bound after the deprovision lists the agent's instances.
func TestDeleteAgentType_HoldsTheAgentLock(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	held := false
	rt.onDeprovision = func() { held = repo.agentLockHeld.Load() }
	if err := svc.DeleteAgentType(context.Background(), at.ID); err != nil {
		t.Fatal(err)
	}
	if !held || repo.agentLockCalls.Load() != 2 {
		t.Errorf("deprovision under the lock = %v after %d lock calls, want true after 2", held, repo.agentLockCalls.Load())
	}
}

func TestDeleteAgentType_AlreadyDeleting_SkipsStateTransition(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)

	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	// Force state to deleting directly so SetAgentTypeState would conflict.
	repo.agentTypes[at.ID].State = AgentTypeStateDeleting
	repo.slugIndex["t-1:bot"].State = AgentTypeStateDeleting

	if err := svc.DeleteAgentType(context.Background(), at.ID); err != nil {
		t.Fatalf("retry of stuck deletion should succeed: %v", err)
	}
	if len(rt.deprovisionedAgentTypes) != 1 {
		t.Error("the agent should still be deprovisioned")
	}
}

func TestDeleteAgentType_NotFound(t *testing.T) {
	svc, _, _, _ := newTestService(t)

	err := svc.DeleteAgentType(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for missing agent type")
	}
}

func TestDeleteAgentType_KeepsRunsAndEndsUnfinishedOnes(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	for id, state := range map[string]RunState{
		"run-pending": RunStatePending, "run-active": RunStateActive,
		"run-idle": RunStateIdle, "run-done": RunStateCompleted,
	} {
		seedRun(t, repo, Run{ID: id, TenantID: "t-1", AgentTypeID: at.ID, State: state})
	}

	if err := svc.DeleteAgentType(context.Background(), at.ID); err != nil {
		t.Fatalf("DeleteAgentType: %v", err)
	}

	want := map[string]RunState{
		"run-pending": RunStateFailed, "run-active": RunStateFailed,
		"run-idle": RunStateCompleted, "run-done": RunStateCompleted,
	}
	for id, state := range want {
		run, ok := repo.runs[id]
		if !ok {
			t.Errorf("%s was deleted, want it kept", id)
			continue
		}
		if run.State != state {
			t.Errorf("%s state = %s, want %s", id, run.State, state)
		}
	}
	slices.Sort(rt.deletedSandboxes)
	if !slices.Equal(rt.deletedSandboxes, []string{"run-active", "run-idle", "run-pending"}) {
		t.Errorf("deleted sandboxes = %v, want the three unfinished runs", rt.deletedSandboxes)
	}
	if ev := repo.events["run-idle"]; len(ev) != 1 || ev[0].EventType != "run_state" || string(ev[0].Payload) != `{"state":"completed"}` {
		t.Errorf("run-idle events = %+v, want one run_state completed", ev)
	}
	if ev := repo.events["run-done"]; len(ev) != 0 {
		t.Errorf("run-done events = %+v, want none", ev)
	}
}

func TestDeleteAgentType_PublishesEndOfCancelledRun(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})
	live, cancel := svc.SubscribeRun("run-1")
	defer cancel()

	if err := svc.DeleteAgentType(context.Background(), at.ID); err != nil {
		t.Fatalf("DeleteAgentType: %v", err)
	}
	// The reason comes before the end, after which a reader stops.
	for _, want := range []PushedEvent{
		{Type: "run_error", Payload: json.RawMessage(`{"code":"agent_deleted","message":"The agent was deleted while this run was open."}`)},
		{Type: "run_state", Payload: json.RawMessage(`{"state":"failed"}`)},
	} {
		select {
		case ev := <-live:
			if ev.Type != want.Type || string(ev.Payload) != string(want.Payload) || ev.SequenceNo == 0 {
				t.Errorf("event = %+v, want a sequenced %s %s", ev, want.Type, want.Payload)
			}
		default:
			t.Fatalf("live subscriber got no %s for the cancelled run", want.Type)
		}
	}
}

func TestDeletedAgentType_RunsStayReadable(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateCompleted})
	if err := svc.DeleteAgentType(context.Background(), at.ID); err != nil {
		t.Fatalf("DeleteAgentType: %v", err)
	}

	if _, err := svc.GetRun(context.Background(), "run-1"); err != nil {
		t.Errorf("GetRun of a deleted agent's run: %v", err)
	}
	runs, err := svc.ListRuns(context.Background(), "t-1", "")
	if err != nil || len(runs) != 1 {
		t.Errorf("ListRuns = %+v, %v; want the deleted agent's run", runs, err)
	}
	if err := svc.TerminateRun(context.Background(), "run-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("TerminateRun = %v, want ErrNotFound for a deleted agent", err)
	}
	if _, err := svc.StartAndSchedule(context.Background(), StartRunRequest{TenantID: "t-1", AgentTypeID: at.ID}); !errors.Is(err, ErrNotFound) {
		t.Errorf("StartRun = %v, want ErrNotFound for a deleted agent", err)
	}
	if types, err := svc.ListAgentTypes(context.Background(), "t-1"); err != nil || len(types) != 0 {
		t.Errorf("ListAgentTypes = %+v, %v; want the deleted agent left out", types, err)
	}
}

// ── GetRun / ListRuns ─────────────────────────────────────────────────────────

func TestGetRun_Found(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	run := seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})

	got, err := svc.GetRun(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != run.ID {
		t.Errorf("ID = %q, want %q", got.ID, run.ID)
	}
}

func TestGetRun_NotFound(t *testing.T) {
	svc, _, _, _ := newTestService(t)

	_, err := svc.GetRun(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestListRuns_FiltersByTenant(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})
	seedRun(t, repo, Run{ID: "run-2", TenantID: "t-2", AgentTypeID: "at-1", State: RunStateActive})

	runs, err := svc.ListRuns(context.Background(), "t-1", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(runs) != 1 || runs[0].ID != "run-1" {
		t.Errorf("expected only t-1's run, got %+v", runs)
	}
}

// ── PublishEvent / SubscribeRun ───────────────────────────────────────────────

func TestPublishEvent_DeliveredToSubscriber(t *testing.T) {
	svc, _, _, _ := newTestService(t)

	ch, cancel := svc.SubscribeRun("run-1")
	defer cancel()

	svc.PublishEvent(context.Background(), "run-1", PushedEvent{Type: "text_delta"})

	select {
	case ev := <-ch:
		if ev.Type != "text_delta" {
			t.Errorf("event type = %q, want text_delta", ev.Type)
		}
	default:
		t.Error("expected event on channel")
	}
}

func TestPublishEvent_WrongRunID_NotDelivered(t *testing.T) {
	svc, _, _, _ := newTestService(t)

	ch, cancel := svc.SubscribeRun("run-A")
	defer cancel()

	svc.PublishEvent(context.Background(), "run-B", PushedEvent{Type: "text_delta"})

	select {
	case <-ch:
		t.Error("event for run-B should not reach run-A subscriber")
	default:
	}
}

// ── GetAgentType / ListAgentTypes ─────────────────────────────────────────────

func TestGetAgentType_Found(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})

	got, err := svc.GetAgentType(context.Background(), at.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != at.ID {
		t.Errorf("ID = %q, want %q", got.ID, at.ID)
	}
}

func TestGetAgentType_NotFound(t *testing.T) {
	svc, _, _, _ := newTestService(t)

	_, err := svc.GetAgentType(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestListAgentTypes_FiltersByTenant(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot-a"})
	seedAgentType(t, repo, AgentType{ID: "at-2", TenantID: "t-2", Slug: "bot-b"})

	types, err := svc.ListAgentTypes(context.Background(), "t-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(types) != 1 || types[0].ID != "at-1" {
		t.Errorf("expected only t-1's agent type, got %+v", types)
	}
}

// ApplyAll applies every active agent type and skips the others.
func TestApplyAll_AppliesActiveAgentTypes(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "one"})
	seedAgentType(t, repo, AgentType{ID: "at-2", TenantID: "t-2", Slug: "two"})
	seedAgentType(t, repo, AgentType{ID: "at-3", TenantID: "t-1", Slug: "three"})
	repo.agentTypes["at-3"].State = AgentTypeStateProvisioning

	svc.at.ApplyAll(context.Background(), repo)

	got := append([]string(nil), rt.provisionedAgentTypes...)
	slices.Sort(got)
	if !slices.Equal(got, []string{"at-1", "at-2"}) {
		t.Errorf("applied %v, want at-1 and at-2", got)
	}
}

// ── StartRun ──────────────────────────────────────────────────────────────────

func TestStartRun_HappyPath(t *testing.T) {
	svc, repo, rt, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{
		ID: "at-1", TenantID: "t-1", Slug: "bot",
		Framework:         AgentFrameworkClaudeCode,
		SystemPrompt:      "be helpful",
		MaxConcurrentRuns: 5,
	})

	run, err := svc.StartAndSchedule(context.Background(), StartRunRequest{
		TenantID:    "t-1",
		AgentTypeID: at.ID,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if run.State != RunStateActive {
		t.Errorf("run state = %q, want active", run.State)
	}
	if run.AgentTypeID != at.ID {
		t.Errorf("AgentTypeID = %q, want %q", run.AgentTypeID, at.ID)
	}
	if len(rt.provisionedAgentTypes) != 0 {
		t.Errorf("run start provisioned %v, want no full provision", rt.provisionedAgentTypes)
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if len(sm.sessions) != 1 {
		t.Fatalf("expected 1 session-manager call, got %d", len(sm.sessions))
	}
	if sm.sessions[0].SystemPrompt != "be helpful" {
		t.Errorf("SystemPrompt not forwarded: %q", sm.sessions[0].SystemPrompt)
	}
	if sm.sessions[0].Framework != string(AgentFrameworkClaudeCode) {
		t.Errorf("Framework not forwarded: got %q, want %q", sm.sessions[0].Framework, AgentFrameworkClaudeCode)
	}
}

// A run start creates no sandbox container: the agent asks for one when it needs it.
func TestStartRun_CreatesNoSandbox(t *testing.T) {
	svc, repo, rt, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{
		ID: "at-1", TenantID: "t-1", Slug: "bot",
		Framework:         AgentFrameworkClaudeCode,
		MaxConcurrentRuns: 5,
	})

	if _, err := svc.StartAndSchedule(context.Background(), StartRunRequest{TenantID: "t-1", AgentTypeID: at.ID}); err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	sm.mu.Lock()
	defer sm.mu.Unlock()
	if len(sm.sessions) != 1 {
		t.Fatalf("expected 1 session-manager call, got %d", len(sm.sessions))
	}
	if rt.provisionSandboxCalls != 0 {
		t.Errorf("provisionSandboxCalls = %d, want 0", rt.provisionSandboxCalls)
	}
}

func TestStartRun_TenantMismatch(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})

	_, err := svc.StartAndSchedule(context.Background(), StartRunRequest{
		TenantID:    "t-other",
		AgentTypeID: at.ID,
	})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound for tenant mismatch, got %v", err)
	}
}

func TestStartRun_AgentTypeNotFound(t *testing.T) {
	svc, _, _, _ := newTestService(t)

	_, err := svc.StartAndSchedule(context.Background(), StartRunRequest{
		TenantID:    "t-1",
		AgentTypeID: "nonexistent",
	})
	if err == nil {
		t.Fatal("expected error for missing agent type")
	}
}

// ── TerminateRun ──────────────────────────────────────────────────────────────

func TestTerminateRun_IdleRunClosesSession(t *testing.T) {
	svc, repo, _, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	run := seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateIdle, InstanceID: "inst-0"})

	if err := svc.TerminateRun(context.Background(), run.ID); err != nil {
		t.Fatalf("TerminateRun: %v", err)
	}
	if len(sm.closedSessions) != 1 {
		t.Errorf("closed sessions = %d, want 1", len(sm.closedSessions))
	}
}

func TestTerminateRun_ActiveRun(t *testing.T) {
	svc, repo, _, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	run := seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive, InstanceID: "inst-0"})

	if err := svc.TerminateRun(context.Background(), run.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	sm.mu.Lock()
	if len(sm.closedSessions) != 1 {
		t.Errorf("expected 1 close-session call, got %d", len(sm.closedSessions))
	}
	sm.mu.Unlock()
	assertTerminated(t, repo, run.ID)
	if len(repo.sandboxDeleted) != 1 {
		t.Errorf("sandbox deletions recorded = %v, want one", repo.sandboxDeleted)
	}
	if err := svc.TerminateRun(context.Background(), run.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second terminate = %v, want ErrNotFound", err)
	}
}

// assertTerminated checks the run is kept as terminated and marked deleted.
func assertTerminated(t *testing.T, repo *mockRepository, id string) {
	t.Helper()
	run, err := repo.GetRun(context.Background(), id)
	if err != nil {
		t.Fatalf("terminated run must stay readable: %v", err)
	}
	if run.State != RunStateTerminated || run.DeletedAt == nil {
		t.Errorf("state %s, deleted_at %v, want terminated and set", run.State, run.DeletedAt)
	}
}

func TestTerminateRun_InactiveRun_SkipsSessionClose(t *testing.T) {
	svc, repo, _, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	run := seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateCompleted})

	if err := svc.TerminateRun(context.Background(), run.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	sm.mu.Lock()
	if len(sm.closedSessions) != 0 {
		t.Error("should not call CloseSession for a completed run")
	}
	sm.mu.Unlock()
	// A run that already ended keeps its outcome.
	if got, _ := repo.GetRun(context.Background(), run.ID); got.State != RunStateCompleted || got.DeletedAt == nil {
		t.Errorf("state %s, deleted_at %v, want completed and set", got.State, got.DeletedAt)
	}
}

func TestTerminateRun_SessionNotFoundContinues(t *testing.T) {
	svc, repo, _, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	run := seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})

	sm.closeSessionErr = sessionmanager.ErrSessionNotFound

	if err := svc.TerminateRun(context.Background(), run.ID); err != nil {
		t.Fatalf("ErrSessionNotFound should be tolerated, got: %v", err)
	}
	assertTerminated(t, repo, run.ID)
}

func TestTerminateRun_SMNetworkError_ContinuesToDBCleanup(t *testing.T) {
	svc, repo, _, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", MaxConcurrentRuns: 5})
	run := seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})

	// A general network error (not ErrSessionNotFound) should still be tolerated;
	// the service logs and proceeds to delete the run from the DB.
	sm.closeSessionErr = errors.New("connection refused")

	if err := svc.TerminateRun(context.Background(), run.ID); err != nil {
		t.Fatalf("network error from SM should be tolerated, got: %v", err)
	}
	assertTerminated(t, repo, run.ID)
}

func TestTerminateRun_NotFound(t *testing.T) {
	svc, _, _, _ := newTestService(t)

	err := svc.TerminateRun(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for missing run")
	}
}

// ── TransitionRunState ────────────────────────────────────────────────────────

func TestTransitionRunState_UpdatesStateAndPublishesEvent(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})

	ch, cancel := svc.SubscribeRun("run-1")
	defer cancel()

	if err := svc.TransitionRunState(context.Background(), "run-1", RunStateActive, RunStateIdle); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	select {
	case ev := <-ch:
		if ev.Type != "run_state" {
			t.Errorf("event type = %q, want run_state", ev.Type)
		}
	default:
		t.Error("expected event to be published to pubsub")
	}

	evs, _ := repo.ListRunEvents(context.Background(), "run-1", 0)
	if len(evs) != 1 || evs[0].EventType != "run_state" {
		t.Errorf("expected run_state persisted event, got %+v", evs)
	}
}

func TestTransitionRunState_DeprovisionsSandboxOnComplete(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateIdle})

	if err := svc.TransitionRunState(context.Background(), "run-1", RunStateIdle, RunStateCompleted); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	rt.mu.Lock()
	sandboxDeleted := len(rt.deletedSandboxes) == 1 && rt.deletedSandboxes[0] == "run-1"
	rt.mu.Unlock()
	if !sandboxDeleted {
		t.Error("expected sandbox to be deprovisioned on completion")
	}
}

func TestTransitionRunState_DeprovisionsSandboxOnFailed(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})

	if err := svc.TransitionRunState(context.Background(), "run-1", RunStateActive, RunStateFailed); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	rt.mu.Lock()
	sandboxDeleted := len(rt.deletedSandboxes) == 1
	rt.mu.Unlock()
	if !sandboxDeleted {
		t.Error("expected sandbox to be deprovisioned on failure")
	}
}

func TestTransitionRunState_Conflict(t *testing.T) {
	recorder := spanRecorder()

	tests := []struct {
		name       string
		repoErr    error
		wantStatus codes.Code
	}{
		{name: "conflict leaves the span unset", wantStatus: codes.Unset},
		{name: "write failure marks the span", repoErr: errors.New("connection reset"), wantStatus: codes.Error},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo, _, _ := newTestService(t)
			seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStatePending})
			repo.setRunStateErr = tt.repoErr
			recorder.Reset()

			if err := svc.TransitionRunState(context.Background(), "run-1", RunStateActive, RunStateIdle); err == nil {
				t.Fatal("expected an error")
			}

			var status *sdktrace.Status
			for _, s := range recorder.Ended() {
				if s.Name() == "agents.Transition" {
					st := s.Status()
					status = &st
				}
			}
			// An unrecorded span would read as Unset and pass the conflict case.
			if status == nil {
				t.Fatal("no agents.Transition span recorded")
			}
			if status.Code != tt.wantStatus {
				t.Errorf("agents.Transition status = %v, want %v", status.Code, tt.wantStatus)
			}
		})
	}
}

// ── SendMessage ───────────────────────────────────────────────────────────────

func TestSendMessage_HappyPath(t *testing.T) {
	svc, repo, _, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", MaxConcurrentRuns: 5})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})

	if err := svc.SendMessage(context.Background(), "run-1", "hello"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	repo.mu.Lock()
	if len(repo.messages) != 1 || repo.messages[0].Content != "hello" {
		t.Errorf("message not persisted: %+v", repo.messages)
	}
	repo.mu.Unlock()

	sm.mu.Lock()
	if len(sm.sentMessages) != 1 || sm.sentMessages[0] != "hello" {
		t.Errorf("message not forwarded to session-manager: %+v", sm.sentMessages)
	}
	sm.mu.Unlock()
}

func TestSendMessage_NonActiveRun(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", MaxConcurrentRuns: 5})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateCompleted})

	err := svc.SendMessage(context.Background(), "run-1", "hello")
	if err == nil {
		t.Fatal("expected error when sending to a non-active run")
	}
}

func TestSendMessage_RunNotFound(t *testing.T) {
	svc, _, _, _ := newTestService(t)

	err := svc.SendMessage(context.Background(), "nonexistent", "hello")
	if err == nil {
		t.Fatal("expected error for missing run")
	}
}

// ── ProvisionSandbox ──────────────────────────────────────────────────────────

func TestProvisionSandbox_HappyPath(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})

	rt.sandboxEndpoint = "10.0.0.5:50051"

	sandbox, err := svc.ProvisionSandbox(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sandbox.Endpoint != "10.0.0.5:50051" {
		t.Errorf("endpoint = %q, want 10.0.0.5:50051", sandbox.Endpoint)
	}
	if sandbox.ExecToken == "" {
		t.Error("expected an exec token alongside the endpoint")
	}
}

func TestProvisionSandbox_RunNotFound(t *testing.T) {
	svc, _, _, _ := newTestService(t)

	_, err := svc.ProvisionSandbox(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for missing run")
	}
}

// ── UpdateAgentType ───────────────────────────────────────────────────────────

func TestUpdateAgentType_PartialFields(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedAgentType(t, repo, AgentType{
		ID:           "at-1",
		TenantID:     "t-1",
		Slug:         "bot",
		Name:         "Original Name",
		Description:  "Original Desc",
		SystemPrompt: "Original Prompt",
	})

	newName := "Updated Name"
	updated, err := svc.UpdateAgentType(context.Background(), UpdateAgentTypeRequest{
		ID:   "at-1",
		Name: &newName,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.Name != "Updated Name" {
		t.Errorf("name = %q, want Updated Name", updated.Name)
	}
	// Unset fields must be preserved.
	if updated.Description != "Original Desc" {
		t.Errorf("description changed unexpectedly: %q", updated.Description)
	}
	if updated.SystemPrompt != "Original Prompt" {
		t.Errorf("system_prompt changed unexpectedly: %q", updated.SystemPrompt)
	}
}

func TestUpdateAgentType_AllFields(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})

	newName := "New Name"
	newDesc := "New Desc"
	newPrompt := "New Prompt"
	newMax := 10
	updated, err := svc.UpdateAgentType(context.Background(), UpdateAgentTypeRequest{
		ID:                "at-1",
		Name:              &newName,
		Description:       &newDesc,
		SystemPrompt:      &newPrompt,
		MaxConcurrentRuns: &newMax,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.Name != newName || updated.Description != newDesc ||
		updated.SystemPrompt != newPrompt || updated.MaxConcurrentRuns != newMax {
		t.Errorf("unexpected update result: %+v", updated)
	}
}

func TestUpdateAgentType_NotFound(t *testing.T) {
	svc, _, _, _ := newTestService(t)
	newName := "x"
	err := func() error {
		_, err := svc.UpdateAgentType(context.Background(), UpdateAgentTypeRequest{ID: "missing", Name: &newName})
		return err
	}()
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

// ── SendMessage (idle state) ──────────────────────────────────────────────────

func TestSendMessage_IdleRun(t *testing.T) {
	svc, repo, _, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", MaxConcurrentRuns: 5})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateIdle})

	if err := svc.SendMessage(context.Background(), "run-1", "follow up"); err != nil {
		t.Fatalf("idle run must accept messages, got: %v", err)
	}

	sm.mu.Lock()
	forwarded := len(sm.sentMessages) == 1 && sm.sentMessages[0] == "follow up"
	sm.mu.Unlock()
	if !forwarded {
		t.Error("message not forwarded to session-manager for idle run")
	}
}

func TestSendMessage_RejectsStartingRun(t *testing.T) {
	for _, state := range []RunState{RunStatePending, RunStateStarting} {
		t.Run(string(state), func(t *testing.T) {
			svc, repo, _, sm := newTestService(t)
			at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
			seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: state})

			if err := svc.SendMessage(context.Background(), "run-1", "hello"); !errors.Is(err, ErrRunStarting) {
				t.Errorf("err = %v, want ErrRunStarting", err)
			}
			if len(sm.sentMessages) != 0 || len(repo.messages) != 0 {
				t.Errorf("a message to a starting run was stored or forwarded")
			}
		})
	}
}

func TestSendMessage_RejectsTerminalStates(t *testing.T) {
	for _, state := range []RunState{RunStateCompleted, RunStateFailed} {
		t.Run(string(state), func(t *testing.T) {
			svc, repo, _, _ := newTestService(t)
			at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
			seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: state})

			err := svc.SendMessage(context.Background(), "run-1", "hello")
			if err == nil {
				t.Fatalf("state %s: expected rejection, got nil", state)
			}
			if !errors.Is(err, ErrRunNotAcceptingMessages) {
				t.Errorf("state %s: want ErrRunNotAcceptingMessages, got %v", state, err)
			}
		})
	}
}

// ── InterruptRun ──────────────────────────────────────────────────────────────

func TestInterruptRun_HappyPath(t *testing.T) {
	svc, repo, _, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", MaxConcurrentRuns: 5})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})

	if err := svc.InterruptRun(context.Background(), "run-1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	sm.mu.Lock()
	interrupted := len(sm.interruptedRuns) == 1 && sm.interruptedRuns[0] == "run-1"
	sm.mu.Unlock()
	if !interrupted {
		t.Error("interrupt not forwarded to session-manager")
	}
}

func TestInterruptRun_RejectsNonActive(t *testing.T) {
	for _, state := range []RunState{RunStateIdle, RunStateCompleted, RunStateFailed, RunStatePending} {
		t.Run(string(state), func(t *testing.T) {
			svc, repo, _, _ := newTestService(t)
			at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
			seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: state})

			err := svc.InterruptRun(context.Background(), "run-1")
			if err == nil {
				t.Fatalf("state %s: expected rejection, got nil", state)
			}
		})
	}
}

func TestInterruptRun_RunNotFound(t *testing.T) {
	svc, _, _, _ := newTestService(t)
	err := svc.InterruptRun(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for missing run")
	}
}

// ── ListRunEvents ─────────────────────────────────────────────────────────────

func TestListRunEvents_ReturnsEventsAfterSeqNo(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})

	ctx := context.Background()
	repo.AppendRunEvent(ctx, RunEvent{RunID: "run-1", EventType: "text_delta"})   //nolint:errcheck
	repo.AppendRunEvent(ctx, RunEvent{RunID: "run-1", EventType: "tool_use"})     //nolint:errcheck
	repo.AppendRunEvent(ctx, RunEvent{RunID: "run-1", EventType: "message_stop"}) //nolint:errcheck

	evs, err := svc.ListRunEvents(ctx, "run-1", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(evs) != 3 {
		t.Fatalf("expected 3 events, got %d", len(evs))
	}

	evs2, err := svc.ListRunEvents(ctx, "run-1", evs[1].SequenceNo)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(evs2) != 1 || evs2[0].EventType != "message_stop" {
		t.Errorf("expected 1 event after seqNo %d, got %+v", evs[1].SequenceNo, evs2)
	}
}

func TestListRunEvents_EmptyResult(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})

	evs, err := svc.ListRunEvents(context.Background(), "run-1", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(evs) != 0 {
		t.Errorf("expected no events, got %d", len(evs))
	}
}

// A message or interrupt to a run whose agent container is gone ends the run and is refused as a closed run's.
func TestCallToLostInstanceEndsRun(t *testing.T) {
	refused := errors.New("connection refused")
	noRecord := fmt.Errorf("look up instance inst-0: %w", dockerruntime.ErrNoRecord)
	send := func(svc *testServiceFacade) error { return svc.SendMessage(context.Background(), "run-1", "hello") }
	interrupt := func(svc *testServiceFacade) error { return svc.InterruptRun(context.Background(), "run-1") }
	for name, tc := range map[string]struct {
		state     RunState
		addrErr   error
		callErr   error
		finished  []string
		call      func(*testServiceFacade) error
		want      RunState
		wantError bool
		stored    int
	}{
		"message, no registry row, idle":      {RunStateIdle, noRecord, nil, nil, send, RunStateCompleted, false, 0},
		"message, no registry row, active":    {RunStateActive, noRecord, nil, nil, send, RunStateFailed, true, 0},
		"message, container exited":           {RunStateActive, nil, refused, []string{"inst-0"}, send, RunStateFailed, true, 1},
		"message, instance alive":             {RunStateActive, nil, refused, nil, send, RunStateActive, false, 1},
		"message, registry unreadable":        {RunStateActive, refused, nil, nil, send, RunStateActive, false, 0},
		"interrupt, no registry row":          {RunStateActive, noRecord, nil, nil, interrupt, RunStateFailed, true, 0},
		"interrupt, container exited":         {RunStateActive, nil, refused, []string{"inst-0"}, interrupt, RunStateFailed, true, 0},
		"interrupt, another container exited": {RunStateActive, nil, refused, []string{"inst-9"}, interrupt, RunStateActive, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			svc, repo, rt, sm := newTestService(t)
			at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
			seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: tc.state, InstanceID: "inst-0"})
			rt.addrErr, rt.finished = tc.addrErr, tc.finished
			sm.sendMessageErr, sm.interruptSessionErr = tc.callErr, tc.callErr

			err := tc.call(svc)
			ended := tc.want != RunStateActive
			if err == nil || errors.Is(err, ErrRunNotAcceptingMessages) != ended {
				t.Errorf("err = %v, want a closed run: %v", err, ended)
			}
			if got := repo.runs["run-1"].State; got != tc.want {
				t.Errorf("state = %s, want %s", got, tc.want)
			}
			if len(repo.messages) != tc.stored {
				t.Errorf("stored %d messages, want %d", len(repo.messages), tc.stored)
			}
			var gotError bool
			for _, e := range repo.events["run-1"] {
				gotError = gotError || e.EventType == "run_error" && strings.Contains(string(e.Payload), `"subprocess_exit"`)
			}
			if gotError != tc.wantError {
				t.Errorf("run_error recorded = %v, want %v", gotError, tc.wantError)
			}
			if deleted := len(rt.deletedSandboxes) == 1; deleted != ended {
				t.Errorf("sandbox deleted = %v, want %v", deleted, ended)
			}
		})
	}
}

// Only a run that lost its container in the middle of a turn was cut off. One whose container ran out of memory would
// run out again.
func TestLostInstance_SaysWhy(t *testing.T) {
	for name, tc := range map[string]struct {
		outOfMemory []string
		want        string
	}{
		"gone":          {nil, `{"code":"subprocess_exit","message":"The agent's container stopped before the turn finished. Start a new run to continue.","cut_off":true}`},
		"out of memory": {[]string{"inst-0"}, `{"code":"out_of_memory","message":"The agent's container ran out of memory and stopped before the turn finished."}`},
	} {
		t.Run(name, func(t *testing.T) {
			svc, repo, rt, sm := newTestService(t)
			at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
			seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive, InstanceID: "inst-0"})
			rt.finished, rt.outOfMemory = []string{"inst-0"}, tc.outOfMemory
			sm.sendMessageErr = errors.New("connection refused")
			if err := svc.SendMessage(context.Background(), "run-1", "hello"); !errors.Is(err, ErrRunNotAcceptingMessages) {
				t.Fatalf("err = %v", err)
			}
			var got string
			for _, e := range repo.events["run-1"] {
				if e.EventType == "run_error" {
					got = string(e.Payload)
				}
			}
			if got != tc.want {
				t.Errorf("run_error = %s\nwant %s", got, tc.want)
			}
		})
	}
}

// The registry row can go while the message is on its way to the instance.
func TestSendMessage_InstanceRemovedDuringSend(t *testing.T) {
	svc, repo, rt, sm := newTestService(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateIdle, InstanceID: "inst-0"})
	rt.addrErr, rt.addrErrAfter = fmt.Errorf("look up: %w", dockerruntime.ErrNoRecord), 1
	sm.sendMessageErr = errors.New("status 401")

	if err := svc.SendMessage(context.Background(), "run-1", "hello"); !errors.Is(err, ErrRunNotAcceptingMessages) {
		t.Errorf("err = %v, want ErrRunNotAcceptingMessages", err)
	}
	if got := repo.runs["run-1"].State; got != RunStateFailed {
		t.Errorf("state = %s, want failed", got)
	}
}

// A message the agent did not take leaves the run in a state that still takes one, or ends it when its session is gone.
func TestSendMessage_ForwardFailed(t *testing.T) {
	refused := errors.New("connection reset")
	sessionGone := fmt.Errorf("send: %w", sessionmanager.ErrSessionNotFound)
	tests := []struct {
		name    string
		state   RunState
		sendErr error
		// during happens while the message is on its way.
		during    func(cancel context.CancelFunc, repo *mockRepository)
		wantErr   error
		wantState RunState
	}{
		{name: "the instance answers with an error", state: RunStateIdle, sendErr: refused, wantErr: refused, wantState: RunStateIdle},
		{name: "the instance has no session", state: RunStateIdle, sendErr: sessionGone, wantErr: ErrRunNotAcceptingMessages, wantState: RunStateCompleted},
		{
			name: "the caller has gone away", state: RunStateIdle, sendErr: context.Canceled,
			during:  func(cancel context.CancelFunc, _ *mockRepository) { cancel() },
			wantErr: context.Canceled, wantState: RunStateIdle,
		},
		{
			name: "the session reports first", state: RunStateIdle, sendErr: sessionGone,
			during: func(_ context.CancelFunc, repo *mockRepository) {
				_ = repo.SetRunState(context.Background(), "run-1", RunStateActive, RunStateFailed)
			},
			wantErr: ErrRunNotAcceptingMessages, wantState: RunStateFailed,
		},
		{name: "the run was already active", state: RunStateActive, sendErr: refused, wantErr: refused, wantState: RunStateActive},
		{name: "an active run has no session", state: RunStateActive, sendErr: sessionGone, wantErr: sessionmanager.ErrSessionNotFound, wantState: RunStateActive},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo, _, sm := newTestService(t)
			at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
			seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: tt.state, InstanceID: "inst-0"})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			sm.sendMessageErr = tt.sendErr
			if tt.during != nil {
				sm.onSendMessage = func() { tt.during(cancel, repo) }
			}

			if err := svc.SendMessage(ctx, "run-1", "hello"); !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
			if got := repo.runs["run-1"].State; got != tt.wantState {
				t.Errorf("state = %s, want %s", got, tt.wantState)
			}
		})
	}
}

// ── StartReaper ───────────────────────────────────────────────────────────────

func newTestServiceWithReaper(t *testing.T) (*testServiceFacade, *mockRepository, *mockRuntime, *mockSMClient) {
	t.Helper()
	repo := newMockRepository()
	rt := &mockRuntime{}
	sm := &mockSMClient{}
	logger := logging.NewLoggerWithOutput(io.Discard)
	authz := NewAuthz(&allowAllEvaluator{})
	atSvc := NewAgentTypeService(
		repo, repo, rt, authz, nil, lockedTenants{},
		AgentTypeServiceConfig{
			MaxConcurrentRuns: 5,
		},
		logger,
	)
	repo.sandboxRows = rt.sandboxRuns
	runSvc, err := NewRunService(
		repo, repo, sm, rt, NewPubSub(), authz, repo, rt, rt, rt, repo, repo,
		RunServiceConfig{
			DefaultEnvironmentSize: testSizes.Default,
			StaleRunTimeout:        time.Minute, // shorter than UpdatedAt back-dating in tests
			ReaperInterval:         20 * time.Millisecond,
			Brand:                  brand.MustNew("keelgate"),
		},
		logger,
	)
	if err != nil {
		t.Fatal(err)
	}
	return &testServiceFacade{at: atSvc, run: runSvc}, repo, rt, sm
}

func TestStartReaper_MarksStaleActiveRunFailed(t *testing.T) {
	svc, repo, rt, _ := newTestServiceWithReaper(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	r := seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})

	// Back-date updated_at so the run appears stale.
	repo.mu.Lock()
	repo.runs[r.ID].UpdatedAt = time.Now().Add(-2 * time.Hour)
	repo.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go svc.StartReaper(ctx)

	// Wait for the sandbox deprovision — the reaper's last step, after the state
	// transition and event publish — so the assertion does not race the reaper.
	waitFor(t, time.Second, func() bool {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		return len(rt.deletedSandboxes) == 1 && rt.deletedSandboxes[0] == r.ID
	})

	repo.mu.Lock()
	state := repo.runs[r.ID].State
	repo.mu.Unlock()
	if state != RunStateFailed {
		t.Errorf("run state = %q, want failed", state)
	}
	// A silent run fails with a run_error, recorded before the failed run_state.
	repo.mu.Lock()
	var types []string
	var errPayload string
	for _, e := range repo.events[r.ID] {
		types = append(types, e.EventType)
		if e.EventType == "run_error" {
			errPayload = string(e.Payload)
		}
	}
	repo.mu.Unlock()
	if !slices.Equal(types, []string{"run_error", "run_state"}) {
		t.Errorf("event types = %v, want [run_error run_state]", types)
	}
	if !strings.Contains(errPayload, `"code":"run_stalled"`) {
		t.Errorf("run_error payload = %s, want code run_stalled", errPayload)
	}
}

// An active run silent past the silence window is reaped though the stale window has not passed.
func TestStartReaper_FailsSilentActiveRunBeforeStaleWindow(t *testing.T) {
	svc, repo, rt, _ := newTestServiceWithReaper(t)
	svc.run.cfg.StaleRunTimeout = time.Hour
	svc.run.cfg.ActiveSilenceTimeout = 10 * time.Minute
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	silent := seedRun(t, repo, Run{ID: "run-silent", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})
	pending := seedRun(t, repo, Run{ID: "run-pending", TenantID: "t-1", AgentTypeID: at.ID, State: RunStatePending})
	repo.mu.Lock()
	repo.runs[silent.ID].UpdatedAt = time.Now().Add(-20 * time.Minute)
	repo.runs[pending.ID].UpdatedAt = time.Now().Add(-20 * time.Minute)
	repo.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go svc.StartReaper(ctx)
	waitFor(t, time.Second, func() bool {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		return len(rt.deletedSandboxes) == 1 && rt.deletedSandboxes[0] == silent.ID
	})
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if got := repo.runs[silent.ID].State; got != RunStateFailed {
		t.Errorf("silent run state = %q, want failed", got)
	}
	if got := repo.runs[pending.ID].State; got != RunStatePending {
		t.Errorf("pending run state = %q, want pending", got)
	}
}

// The runs of a lost instance end at once, well inside the silence window. Another instance's run stays.
func TestStartReaper_EndsRunsOfLostInstance(t *testing.T) {
	svc, repo, rt, _ := newTestServiceWithReaper(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	seedRun(t, repo, Run{ID: "run-active", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive, InstanceID: "inst-0"})
	seedRun(t, repo, Run{ID: "run-idle", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateIdle, InstanceID: "inst-0"})
	seedRun(t, repo, Run{ID: "run-other", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive, InstanceID: "inst-1"})
	repo.lostInstances = []string{"inst-0"}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go svc.StartReaper(ctx)
	waitFor(t, time.Second, func() bool {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		return len(rt.deletedSandboxes) == 2
	})
	repo.mu.Lock()
	defer repo.mu.Unlock()
	for id, want := range map[string]RunState{"run-active": RunStateFailed, "run-idle": RunStateCompleted, "run-other": RunStateActive} {
		if got := repo.runs[id].State; got != want {
			t.Errorf("%s state = %s, want %s", id, got, want)
		}
	}
}

func TestStartReaper_MarksStaleIdleRunCompleted(t *testing.T) {
	svc, repo, rt, _ := newTestServiceWithReaper(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	r := seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateIdle})

	repo.mu.Lock()
	// The test reaper's stale window is one minute.
	repo.runs[r.ID].UpdatedAt = time.Now().Add(-maxIdleTimeoutSecs*time.Second - 2*time.Minute)
	repo.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go svc.StartReaper(ctx)

	// Wait for the sandbox deprovision — the reaper's last step, after the state
	// transition and event publish — so the assertion does not race the reaper.
	waitFor(t, time.Second, func() bool {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		return len(rt.deletedSandboxes) == 1 && rt.deletedSandboxes[0] == r.ID
	})

	repo.mu.Lock()
	state := repo.runs[r.ID].State
	repo.mu.Unlock()
	if state != RunStateCompleted {
		t.Errorf("run state = %q, want completed", state)
	}
	repo.mu.Lock()
	defer repo.mu.Unlock()
	for _, e := range repo.events[r.ID] {
		if e.EventType == "run_error" {
			t.Errorf("idle run reaped to completed got a run_error: %s", e.Payload)
		}
	}
}

// A run idle past the stale window but inside the longest idle timeout stays with its session.
func TestStartReaper_LeavesIdleRunInsideItsLimit(t *testing.T) {
	svc, repo, rt, _ := newTestServiceWithReaper(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	idle := seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateIdle, UpdatedAt: time.Now().Add(-2 * time.Hour)})
	// A stuck run beside it shows the reaper has passed.
	stuck := seedRun(t, repo, Run{ID: "run-2", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive, UpdatedAt: time.Now().Add(-2 * time.Hour)})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go svc.StartReaper(ctx)

	waitFor(t, time.Second, func() bool {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		return slices.Contains(rt.deletedSandboxes, stuck.ID)
	})

	repo.mu.Lock()
	defer repo.mu.Unlock()
	if got := repo.runs[idle.ID].State; got != RunStateIdle {
		t.Errorf("run state = %s, want idle", got)
	}
}

// sandboxLateRuntime ends the run while its sandbox is being created, so the cleanup at its end finds none.
type sandboxLateRuntime struct {
	*mockRuntime
	end func()
}

func (l *sandboxLateRuntime) ProvisionSandbox(ctx context.Context, run Run, slug string, spec SandboxSpec) (Sandbox, error) {
	l.end()
	return l.mockRuntime.ProvisionSandbox(ctx, run, slug, spec)
}

// runReaperUntil runs the reaper until check holds.
func runReaperUntil(t *testing.T, svc *testServiceFacade, check func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.StartReaper(ctx)
	}()
	waitFor(t, time.Second, check)
	cancel()
	<-done
}

func TestStartReaper_RemovesTheSandboxOfARunThatEndedWhileItStarted(t *testing.T) {
	svc, repo, rt, _ := newTestServiceWithReaper(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})
	svc.run.runtime = &sandboxLateRuntime{mockRuntime: rt, end: func() {
		if err := svc.run.Transition(context.Background(), "run-1", RunStateActive, RunStateCompleted); err != nil {
			t.Error(err)
		}
	}}
	if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", "", false); err != nil {
		t.Fatal(err)
	}
	if got := rt.sandboxRuns(); !slices.Equal(got, []string{"run-1"}) {
		t.Fatalf("sandboxes = %v, want the one created after the run ended", got)
	}

	runReaperUntil(t, svc, func() bool { return len(rt.sandboxRuns()) == 0 })
}

func TestStartReaper_RetriesAFailedSandboxRemoval(t *testing.T) {
	svc, repo, rt, _ := newTestServiceWithReaper(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})
	rt.setSandbox("run-1", true)
	rt.deleteSandboxErr = errors.New("docker: context canceled")
	if err := svc.run.Transition(context.Background(), "run-1", RunStateActive, RunStateCompleted); err != nil {
		t.Fatal(err)
	}
	rt.deleteSandboxErr = nil

	runReaperUntil(t, svc, func() bool { return len(rt.sandboxRuns()) == 0 })
}

// A run that waits for a message, or was just resumed, keeps its sandbox.
func TestStartReaper_KeepsTheSandboxOfALiveRun(t *testing.T) {
	svc, repo, rt, _ := newTestServiceWithReaper(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	for id, state := range map[string]RunState{"idle": RunStateIdle, "active": RunStateActive, "ended": RunStateCompleted} {
		seedRun(t, repo, Run{ID: id, TenantID: "t-1", AgentTypeID: at.ID, State: state})
		rt.setSandbox(id, true)
	}
	// The idle run is resumed before the sweep.
	if err := svc.run.Transition(context.Background(), "idle", RunStateIdle, RunStateActive); err != nil {
		t.Fatal(err)
	}

	runReaperUntil(t, svc, func() bool { return !slices.Contains(rt.sandboxRuns(), "ended") })

	if got := rt.sandboxRuns(); !slices.Equal(got, []string{"active", "idle"}) {
		t.Errorf("sandboxes = %v, want those of the live runs", got)
	}
}

func TestStartReaper_DoesNotReapFreshRuns(t *testing.T) {
	svc, repo, rt, _ := newTestServiceWithReaper(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	r := seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})
	// updated_at is time.Now() (fresh) — must not be reaped.
	_ = r

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	go svc.StartReaper(ctx)
	<-ctx.Done()

	repo.mu.Lock()
	state := repo.runs["run-1"].State
	repo.mu.Unlock()
	if state != RunStateActive {
		t.Errorf("fresh run must not be reaped, state = %s", state)
	}

	rt.mu.Lock()
	cleaned := len(rt.deletedSandboxes)
	rt.mu.Unlock()
	if cleaned != 0 {
		t.Errorf("no sandbox should be deleted for fresh run, got %d deletions", cleaned)
	}
}

func TestStartReaper_PublishesPubSubEventOnReap(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithReaper(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	r := seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})

	repo.mu.Lock()
	repo.runs[r.ID].UpdatedAt = time.Now().Add(-2 * time.Hour)
	repo.mu.Unlock()

	ch, cancel := svc.SubscribeRun("run-1")
	defer cancel()

	ctx, cancelCtx := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelCtx()
	go svc.StartReaper(ctx)

	// The run_error comes first, then the failed run_state.
	for _, want := range []string{"run_error", "run_state"} {
		select {
		case ev := <-ch:
			if ev.Type != want {
				t.Fatalf("event type = %q, want %s", ev.Type, want)
			}
			if want == "run_state" && !strings.Contains(string(ev.Payload), `"failed"`) {
				t.Errorf("event payload = %q, want state failed", string(ev.Payload))
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s event from reaper", want)
		}
	}
}

func TestStartReaper_DoesNotReapRunWithRecentEvents(t *testing.T) {
	svc, repo, rt, _ := newTestServiceWithReaper(t)
	at := seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot"})
	r := seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})

	// Stale updated_at (no state transition for a long active turn)...
	repo.mu.Lock()
	repo.runs[r.ID].UpdatedAt = time.Now().Add(-2 * time.Hour)
	repo.mu.Unlock()
	// ...but the run is still streaming events, so it must NOT be reaped.
	if _, err := repo.AppendRunEvent(context.Background(), RunEvent{RunID: r.ID, EventType: "text_delta", Payload: []byte(`{}`)}); err != nil {
		t.Fatalf("seed event: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	go svc.StartReaper(ctx)
	<-ctx.Done()

	repo.mu.Lock()
	state := repo.runs[r.ID].State
	repo.mu.Unlock()
	if state != RunStateActive {
		t.Errorf("active run with recent events must not be reaped, state = %s", state)
	}
	rt.mu.Lock()
	cleaned := len(rt.deletedSandboxes)
	rt.mu.Unlock()
	if cleaned != 0 {
		t.Errorf("no sandbox should be deleted for live run, got %d deletions", cleaned)
	}
}

func TestAgentType_MCPServers(t *testing.T) {
	cases := []struct {
		name  string
		tools []string
		want  []string
	}{
		{"empty", nil, []string{}},
		{"single", []string{"mcp:keelgate:agents:list:use"}, []string{"keelgate"}},
		{
			"multi distinct, first-seen order + dedup",
			[]string{"mcp:keelgate:agents:list:use", "mcp:github:issues:create:use", "mcp:keelgate:agents:create:use"},
			[]string{"keelgate", "github"},
		},
		{"malformed skipped", []string{"not-a-scope", "mcp:", "mcp:keelgate:x:use"}, []string{"keelgate"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			at := AgentType{MCPTools: tc.tools}
			got := at.MCPServers()
			if len(got) != len(tc.want) {
				t.Fatalf("MCPServers() = %v, want %v", got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Errorf("MCPServers()[%d] = %q, want %q (%v)", i, got[i], tc.want[i], got)
				}
			}
		})
	}
}

// PublishEvent is where a pushed event becomes a run_events row. The
// session-manager holds no database connection, so it cannot notice a lost one.
func TestPublishEvent_DurableEventIsRecorded(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})

	ch, cancel := svc.run.SubscribeRun("run-1")
	defer cancel()

	if err := svc.run.PublishEvent(context.Background(), "run-1", PushedEvent{
		Type:    "tool_use",
		Payload: []byte(`{"name":"Bash"}`),
	}); err != nil {
		t.Fatalf("PublishEvent: %v", err)
	}

	events, err := repo.ListRunEvents(context.Background(), "run-1", 0)
	if err != nil {
		t.Fatalf("ListRunEvents: %v", err)
	}
	if len(events) != 1 || events[0].EventType != "tool_use" {
		t.Fatalf("expected one recorded tool_use, got %+v", events)
	}

	select {
	case got := <-ch:
		if got.SequenceNo != events[0].SequenceNo {
			t.Errorf("published sequence %d, recorded %d", got.SequenceNo, events[0].SequenceNo)
		}
	default:
		t.Error("expected the event to reach subscribers")
	}
}

// A failed write still fans out, as an ephemeral event, and reports the failure:
// a subscriber should keep seeing the run while the database is unavailable, and
// the pushing session-manager should learn the row is missing.
func TestPublishEvent_WriteFailureStillPublishesAndReports(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: "at-1", State: RunStateActive})
	repo.appendRunEventErr = errors.New("database is down")

	ch, cancel := svc.run.SubscribeRun("run-1")
	defer cancel()

	err := svc.run.PublishEvent(context.Background(), "run-1", PushedEvent{
		Type:    "tool_use",
		Payload: []byte(`{"name":"Bash"}`),
	})
	if err == nil {
		t.Fatal("expected the write failure to be reported")
	}

	select {
	case got := <-ch:
		if got.SequenceNo != 0 {
			t.Errorf("expected an unsequenced event after a failed write, got %d", got.SequenceNo)
		}
	default:
		t.Error("expected the event to reach subscribers despite the failed write")
	}
}

// An update cannot set the agent's total below 1. Create still treats 0 or less as the default.
func TestMaxConcurrentRuns_Bounds(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", MaxConcurrentRuns: 5})
	for _, n := range []int{0, -1} {
		_, err := svc.UpdateAgentType(context.Background(), UpdateAgentTypeRequest{ID: "at-1", MaxConcurrentRuns: &n})
		if !errors.Is(err, ErrInvalidMaxConcurrentRuns) || repo.agentTypes["at-1"].MaxConcurrentRuns != 5 {
			t.Errorf("update to %d: err = %v, stored %d; want ErrInvalidMaxConcurrentRuns and 5 kept", n, err, repo.agentTypes["at-1"].MaxConcurrentRuns)
		}
	}
	one := 1
	if at, err := svc.UpdateAgentType(context.Background(), UpdateAgentTypeRequest{ID: "at-1", MaxConcurrentRuns: &one}); err != nil || at.MaxConcurrentRuns != 1 {
		t.Errorf("update to 1 = %v, %v; want accepted", at, err)
	}

	at, err := svc.CreateAgentType(context.Background(), CreateAgentTypeRequest{TenantID: "t-1", Name: "Neg", Slug: "neg", MaxConcurrentRuns: -3})
	if err != nil || at.MaxConcurrentRuns != 5 {
		t.Errorf("create with -3 = %v, %v; want the default of 5", at, err)
	}
}

// An agent's idle timeout is unset (0) or 1 to 86400 seconds, on create and on update. Zero on update clears it.
func TestAgentIdleTimeout_Bounds(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t-1", Slug: "bot", MaxConcurrentRuns: 5, IdleTimeoutSecs: 300})
	for _, n := range []int{-1, 86401} {
		_, err := svc.UpdateAgentType(context.Background(), UpdateAgentTypeRequest{ID: "at-1", IdleTimeoutSecs: &n})
		if !errors.Is(err, ErrInvalidIdleTimeout) || repo.agentTypes["at-1"].IdleTimeoutSecs != 300 {
			t.Errorf("update to %d: err = %v, stored %d; want ErrInvalidIdleTimeout and 300 kept", n, err, repo.agentTypes["at-1"].IdleTimeoutSecs)
		}
	}
	sixty := 60
	if at, err := svc.UpdateAgentType(context.Background(), UpdateAgentTypeRequest{ID: "at-1", IdleTimeoutSecs: &sixty}); err != nil || at.IdleTimeoutSecs != 60 {
		t.Errorf("update to 60: %v, %v; want 60", at, err)
	}
	zero := 0
	if at, err := svc.UpdateAgentType(context.Background(), UpdateAgentTypeRequest{ID: "at-1", IdleTimeoutSecs: &zero}); err != nil || at.IdleTimeoutSecs != 0 {
		t.Errorf("update to 0: %v, %v; want it cleared", at, err)
	}
	if _, err := svc.CreateAgentType(context.Background(), CreateAgentTypeRequest{TenantID: "t-1", Name: "x", Slug: "x-bot", IdleTimeoutSecs: 86401}); !errors.Is(err, ErrInvalidIdleTimeout) {
		t.Errorf("create with 86401: err = %v, want ErrInvalidIdleTimeout", err)
	}
}
