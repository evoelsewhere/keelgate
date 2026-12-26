package agents

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
)

// A run's agent_config digest round-trips through real SQL; gated on KEELGATE_TEST_DB_URL (see testRunRepo).
func TestPostgres_SetRunAgentConfig(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	runID := uuid.NewString()
	if _, _, err := r.CreateRun(ctx, Run{ID: runID, TenantID: tenant, AgentTypeID: at.ID}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	run, err := r.GetRun(ctx, runID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if run.AgentConfig != nil {
		t.Fatalf("a new run has agent_config %q, want none", *run.AgentConfig)
	}

	// Init writes only an unset digest. Set replaces it.
	for _, step := range []struct {
		replace      bool
		digest, want string
	}{{false, "first", "first"}, {false, "second", "first"}, {true, "second", "second"}, {false, "third", "second"}} {
		write := r.InitRunAgentConfig
		if step.replace {
			write = func(ctx context.Context, runID, digest, model string, reasoning effort.Level) error {
				return r.SetRunAgentConfig(ctx, runID, digest, model, reasoning, json.RawMessage(`{"bundles":[],"skills":[{"marketplace":"m","path":"p","commit":"c","bundles":["b"]}]}`))
			}
		}
		if err := write(ctx, run.ID, step.digest, "", ""); err != nil {
			t.Fatalf("write agent_config %q: %v", step.digest, err)
		}
		got, err := r.GetRun(ctx, run.ID)
		if err != nil {
			t.Fatalf("GetRun: %v", err)
		}
		if got.AgentConfig == nil || *got.AgentConfig != step.want {
			t.Errorf("after %+v agent_config = %v, want %q", step, got.AgentConfig, step.want)
		}
	}
	listed, err := r.ListRuns(ctx, tenant, RunListQuery{Limit: 10, Scope: RunScope{AgentTypeIDs: []string{at.ID}}})
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(listed) != 1 || listed[0].AgentConfig == nil || *listed[0].AgentConfig != "second" {
		t.Errorf("listed runs %+v, want one with agent_config second", listed)
	}
	var skills struct {
		Skills []struct{ Commit string } `json:"skills"`
	}
	if err := json.Unmarshal(listed[0].Skills, &skills); err != nil || len(skills.Skills) != 1 || skills.Skills[0].Commit != "c" {
		t.Errorf("run skills = %s, %v, want the stored record", listed[0].Skills, err)
	}
	if err := r.SetRunAgentConfig(ctx, uuid.NewString(), "x", "", "", nil); err != nil {
		t.Errorf("SetRunAgentConfig on a missing run: %v", err)
	}
}

// The open runs of an agent name the models its grant must keep.
func TestPostgres_ListOpenRunModels(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	other := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()
	start := func(agentTypeID, model string) string {
		t.Helper()
		id := uuid.NewString()
		if _, _, err := r.CreateRun(ctx, Run{ID: id, TenantID: tenant, AgentTypeID: agentTypeID}); err != nil {
			t.Fatalf("CreateRun: %v", err)
		}
		if err := r.InitRunAgentConfig(ctx, id, "d", model, ""); err != nil {
			t.Fatalf("InitRunAgentConfig: %v", err)
		}
		return id
	}
	want := func(step string, models ...string) {
		t.Helper()
		got, err := r.ListOpenRunModels(ctx, at.ID)
		if err != nil {
			t.Fatalf("ListOpenRunModels: %v", err)
		}
		if !slices.Equal(got, models) {
			t.Errorf("%s: models = %v, want %v", step, got, models)
		}
	}

	first := start(at.ID, "anthropic/sonnet")
	start(at.ID, "anthropic/sonnet")
	start(at.ID, "")
	ended := start(at.ID, "anthropic/haiku")
	start(other.ID, "anthropic/opus")
	want("open runs", "anthropic/haiku", "anthropic/sonnet")

	if _, err := r.TerminateRun(ctx, ended); err != nil {
		t.Fatalf("TerminateRun: %v", err)
	}
	want("after a run ended", "anthropic/sonnet")

	// A second attempt keeps the recorded model until its session is created.
	if err := r.InitRunAgentConfig(ctx, first, "d2", "anthropic/opus", ""); err != nil {
		t.Fatalf("InitRunAgentConfig: %v", err)
	}
	want("a later attempt", "anthropic/sonnet")
	if err := r.SetRunAgentConfig(ctx, first, "d2", "anthropic/opus", "", nil); err != nil {
		t.Fatalf("SetRunAgentConfig: %v", err)
	}
	want("the session that won", "anthropic/opus", "anthropic/sonnet")
	if err := r.SetRunAgentConfig(ctx, first, "d3", "", "", nil); err != nil {
		t.Fatalf("SetRunAgentConfig: %v", err)
	}
	want("a session that names no model", "anthropic/opus", "anthropic/sonnet")
}

// An agent keeps its effort, and a run the one it started with.
func TestPostgres_ReasoningEffort(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()

	at.ReasoningEffort = effort.XHigh
	if err := r.UpdateAgentType(ctx, at); err != nil {
		t.Fatalf("UpdateAgentType: %v", err)
	}
	got, err := r.GetAgentType(ctx, at.ID)
	if err != nil || got.ReasoningEffort != effort.XHigh {
		t.Fatalf("agent effort = %+v, %v", got, err)
	}

	runID := uuid.NewString()
	if _, _, err := r.CreateRun(ctx, Run{ID: runID, TenantID: tenant, AgentTypeID: at.ID}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	want := func(step string, e effort.Level) {
		t.Helper()
		run, err := r.GetRun(ctx, runID)
		if err != nil || run.ReasoningEffort != e {
			t.Errorf("%s: run effort = %v, %v, want %q", step, run, err, e)
		}
	}
	if err := r.InitRunAgentConfig(ctx, runID, "d", "a/m", effort.Low); err != nil {
		t.Fatal(err)
	}
	want("first attempt", effort.Low)
	if err := r.InitRunAgentConfig(ctx, runID, "d2", "a/m", effort.Max); err != nil {
		t.Fatal(err)
	}
	want("a later attempt", effort.Low)
	if err := r.SetRunAgentConfig(ctx, runID, "d3", "", "", nil); err != nil {
		t.Fatal(err)
	}
	want("a session that names no model", effort.Low)
	if err := r.SetRunAgentConfig(ctx, runID, "d4", "a/m", "", nil); err != nil {
		t.Fatal(err)
	}
	want("the session that won", "")
}

// What is behind a digest is kept once, and an agent's versions come from its own runs.
func TestPostgres_AgentConfigVersions(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM agent_configs WHERE tenant_id=$1`, tenant) })
	at, other := seedRunAgentType(t, r, tenant, IdentityModeAutonomous), seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	run := func(agentID, digest string, day int) {
		t.Helper()
		id := uuid.NewString()
		if _, _, err := r.CreateRun(ctx, Run{ID: id, TenantID: tenant, AgentTypeID: agentID}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.pool.Exec(ctx, `UPDATE runs SET agent_config = NULLIF($2, ''), created_at = $3 WHERE id = $1`, id, digest, start.AddDate(0, 0, day)); err != nil {
			t.Fatal(err)
		}
	}
	for _, config := range []string{`{"system_prompt":"Two."}`, `{"system_prompt":"Never stored."}`} {
		if err := r.KeepAgentConfig(ctx, tenant, "two", []byte(config)); err != nil {
			t.Fatal(err)
		}
	}
	run(at.ID, "one", 0)
	run(at.ID, "two", 1)
	run(at.ID, "two", 3)
	run(at.ID, "", 4)
	run(other.ID, "three", 2)

	if _, err := r.pool.Exec(ctx, `UPDATE runs SET model_choice = 'model' WHERE agent_type_id = $1 AND agent_config = 'one'`, at.ID); err != nil {
		t.Fatal(err)
	}

	got, err := r.AgentConfigVersions(ctx, tenant, at.ID, 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("versions %+v, %v, want two", got, err)
	}
	if v := got[0]; v.Digest != "two" || v.Runs != 2 || !v.Own || !v.FirstRunAt.Equal(start.AddDate(0, 0, 1)) || !v.LastRunAt.Equal(start.AddDate(0, 0, 3)) || v.Config == nil || v.Config.SystemPrompt != "Two." {
		t.Errorf("latest version %+v", v)
	}
	if v := got[1]; v.Digest != "one" || v.Config != nil || v.Own {
		t.Errorf("a version without content came back as %+v", v)
	}
	if got, err = r.AgentConfigVersions(ctx, tenant, at.ID, 1); err != nil || len(got) != 1 || got[0].Digest != "two" {
		t.Errorf("one version: %+v, %v", got, err)
	}

	before, ranAt, found, err := r.ConfigBefore(ctx, tenant, at.ID, "two", start.AddDate(0, 0, 3))
	if err != nil || !found || before.Digest != "one" || !ranAt.Equal(start) {
		t.Errorf("before: %+v at %s, %t, %v", before, ranAt, found, err)
	}
	if _, _, found, err = r.ConfigBefore(ctx, tenant, at.ID, "one", start); err != nil || found {
		t.Errorf("the first version has one before it: %t, %v", found, err)
	}
}
