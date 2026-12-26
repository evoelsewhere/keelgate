package agents

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// memConfigs is a configStore in memory. Versions are those of every agent it is asked for by id.
type memConfigs struct {
	kept     map[string][]byte
	versions map[string][]configVersion
	keepErr  error
}

func (m *memConfigs) KeepAgentConfig(_ context.Context, _, digest string, config []byte) error {
	if m.keepErr != nil {
		return m.keepErr
	}
	if m.kept == nil {
		m.kept = map[string][]byte{}
	}
	m.kept[digest] = config
	return nil
}

func (m *memConfigs) AgentConfig(_ context.Context, _, digest string) (storedConfig, error) {
	return decodeConfig(digest, m.kept[digest])
}

func (m *memConfigs) AgentConfigVersions(_ context.Context, _, agentTypeID string, limit int) ([]configVersion, error) {
	v := m.versions[agentTypeID]
	return v[:min(limit, len(v))], nil
}

func (m *memConfigs) ConfigBefore(context.Context, string, string, string, time.Time) (storedConfig, time.Time, bool, error) {
	return storedConfig{}, time.Time{}, false, nil
}

func configVersionOf(digest string, day int, c *agentConfig) configVersion {
	at := time.Date(2026, 12, day, 9, 0, 0, 0, time.UTC)
	return configVersion{storedConfig: storedConfig{Digest: digest, Config: c}, FirstRunAt: at, LastRunAt: at.Add(time.Hour), Runs: day, Own: true}
}

func TestStartClaimed_KeepsTheConfigurationBehindTheDigest(t *testing.T) {
	for name, keepErr := range map[string]error{"kept": nil, "the store is down": errors.New("connection reset")} {
		t.Run(name, func(t *testing.T) {
			f, repo, _, _ := schedulerService(t)
			store := &memConfigs{keepErr: keepErr}
			f.run.SetConfigStore(store)
			run, err := startAndSchedule(startCtx(), f.run, StartRunRequest{AgentTypeID: "at-1", InitialMessage: "fix the build"})
			if err != nil {
				t.Fatal(err)
			}
			if got := repo.runs[run.ID]; got.State != RunStateActive || got.AgentConfig == nil {
				t.Fatalf("run is %s with digest %v, want active with one", got.State, got.AgentConfig)
			}
			if keepErr != nil {
				return
			}
			var c agentConfig
			if err := json.Unmarshal(store.kept[*repo.runs[run.ID].AgentConfig], &c); err != nil {
				t.Fatalf("nothing kept for the run's digest: %v", err)
			}
			if at := repo.agentTypes["at-1"]; c.SystemPrompt != at.SystemPrompt || c.Framework != string(at.Framework) {
				t.Errorf("kept %q on %q, want the agent's %q on %q", c.SystemPrompt, c.Framework, at.SystemPrompt, at.Framework)
			}
		})
	}
}

func TestConfigChanges(t *testing.T) {
	base := func() agentConfig {
		return agentConfig{
			SystemPrompt: "Review.", Model: "m/one", Framework: "evo", Skills: []string{"a@1", "b@1"}, GrantScopes: []string{"events:read"},
			Brief: &agentConfigBrief{Connectors: []Connector{{Connection: "gh", Actions: []string{"contents:read"}, Resources: []string{"shop"}}}, Hosts: []string{"a.example"}},
		}
	}
	for name, tc := range map[string]struct {
		edit func(*agentConfig)
		want []ConfigChange
	}{
		"instructions": {func(c *agentConfig) { c.SystemPrompt = "Review twice." }, []ConfigChange{{Field: "instructions", Before: "Review.", After: "Review twice."}}},
		"model and effort": {func(c *agentConfig) { c.Model, c.ReasoningEffort = "m/two", "high" }, []ConfigChange{
			{Field: "model", Before: "m/one", After: "m/two"}, {Field: "reasoning_effort", After: "high"}}},
		"a skill moved to another commit": {func(c *agentConfig) { c.Skills = []string{"a@2", "b@1"} }, []ConfigChange{{Field: "skills", Added: []string{"a@2"}, Removed: []string{"a@1"}}}},
		"a right on fewer repositories": {func(c *agentConfig) { c.Brief.Connectors[0].Resources = nil }, []ConfigChange{
			{Field: "connectors", Added: []string{"gh contents:read"}, Removed: []string{"gh contents:read on shop"}}}},
		"any host":           {func(c *agentConfig) { c.Brief.Open, c.Brief.Hosts = true, nil }, []ConfigChange{{Field: "hosts", Added: []string{"any host"}, Removed: []string{"a.example"}}}},
		"repository content": {func(c *agentConfig) { c.RepositoryContentOff = true }, []ConfigChange{{Field: "repository_content", Before: "on", After: "off"}}},
		"a limit":            {func(c *agentConfig) { c.Guardrails.RepeatedCallWarn = 9 }, []ConfigChange{{Field: "other"}}},
	} {
		t.Run(name, func(t *testing.T) {
			after := base()
			tc.edit(&after)
			if got := configChanges(base(), after); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// versionedAgent is an agent that works by its second version now.
func versionedAgent(t *testing.T, granted ...string) (*AgentTypeService, *mockRepository, AgentType) {
	t.Helper()
	svc, repo := newModeTestService(t, granted...)
	at := seedModeAgentType(t, repo, IdentityModeAutonomous)
	at.SystemPrompt, at.Framework, at.ModelID, at.ReasoningEffort = "New.", AgentFrameworkEvo, new("m/two"), "high"
	at.GrantScopes = append([]string{"events:read"}, deriveInferenceScopes("m/two")...)
	if err := repo.UpdateAgentType(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	first := &agentConfig{SystemPrompt: "Old.", Model: "m/one", Framework: "codex", GrantScopes: []string{"events:read", "agents:types:write"}, Skills: []string{"a@1"}}
	second := &agentConfig{SystemPrompt: "New.", Model: "m/two", ReasoningEffort: "high", Framework: "evo", GrantScopes: []string{"events:read"}, Skills: []string{"a@1"}}
	svc.SetCallerScopes(append(slices.Clone(broadScopes), heldScopes{"events:read"}...))
	svc.SetConfigStore(&memConfigs{versions: map[string][]configVersion{at.ID: {configVersionOf("d2", 3, second), configVersionOf("d1", 2, first), configVersionOf("d0", 1, nil)}}})
	return svc, repo, at
}

func TestConfigurations_Lists(t *testing.T) {
	svc, _, at := versionedAgent(t, "agents:types:read")
	got, err := svc.Configurations(withTenantCtx(t.Context(), "t-1"), at.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CanRestore {
		t.Error("a caller without the write scope can restore")
	}
	c := got.Configurations
	if len(c) != 3 || !c[0].InUse || c[1].InUse || !c[0].Comparable || c[1].Comparable || c[2].Kept || c[1].First || !c[2].First {
		t.Fatalf("got %+v", c)
	}
	var fields []string
	for _, change := range c[0].Changes {
		fields = append(fields, change.Field)
	}
	if want := []string{"instructions", "model", "reasoning_effort", "framework", "scopes"}; !slices.Equal(fields, want) {
		t.Errorf("changed %v, want %v", fields, want)
	}
}

func TestRestoreConfiguration(t *testing.T) {
	ctx := withTenantCtx(t.Context(), "t-1")
	svc, repo, at := versionedAgent(t, "agents:types:read", "agents:types:write")
	got, err := svc.RestoreConfiguration(ctx, at.ID, "d1")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"instructions", "model", "reasoning_effort", "framework"}; !slices.Equal(got.Restored, want) {
		t.Errorf("restored %v, want %v", got.Restored, want)
	}
	if want := []string{"scopes"}; !slices.Equal(got.NotRestored, want) {
		t.Errorf("not restored %v, want %v", got.NotRestored, want)
	}
	saved := repo.agentTypes[at.ID]
	if saved.SystemPrompt != "Old." || saved.model() != "m/one" || saved.ReasoningEffort != "" || saved.Framework != AgentFrameworkCodex {
		t.Errorf("saved %q %s %q %s", saved.SystemPrompt, saved.model(), saved.ReasoningEffort, saved.Framework)
	}
	// The earlier version could change agents. That right was taken away, and a restore does not bring it back.
	if slices.Contains(saved.GrantScopes, "agents:types:write") {
		t.Errorf("a restore gave the agent a right back: %v", saved.GrantScopes)
	}
	if want := append([]string{"events:read"}, deriveInferenceScopes("m/one")...); !scopeSetsEqual(saved.GrantScopes, want) {
		t.Errorf("scopes %v, want %v", saved.GrantScopes, want)
	}

	// The way back stays open past a gate that holds new versions.
	svc.SetGates(fixedGate{gate: GateHold, verdict: TrialWorse})
	person := withPrincipalCtx(ctx, "t-1", token.PrincipalTypeHuman, "user-1")
	if _, err = svc.RestoreConfiguration(person, at.ID, "d2"); err != nil {
		t.Errorf("the gate holds the way back: %v", err)
	}
	// It is for a person, and for a version that the agent itself worked by.
	var held *heldVersion
	if _, err = svc.RestoreConfiguration(withPrincipalCtx(ctx, "t-1", token.PrincipalTypeAgent, "agent:t-1:x"), at.ID, "d1"); !errors.As(err, &held) {
		t.Errorf("an agent went past the gate: %v", err)
	}
	versions := svc.configs.(*memConfigs).versions[at.ID]
	i := slices.IndexFunc(versions, func(v configVersion) bool { return v.Digest == "d1" })
	versions[i].Own = false
	if _, err = svc.RestoreConfiguration(person, at.ID, "d1"); !errors.As(err, &held) {
		t.Errorf("a version of a run with a chosen model went past the gate: %v", err)
	}
	versions[i].Own = true
	if _, err = svc.RestoreConfiguration(person, at.ID, "d1"); err != nil {
		t.Fatal(err)
	}
	again, err := svc.RestoreConfiguration(ctx, at.ID, "d1")
	if err != nil || len(again.Restored) != 0 {
		t.Errorf("a second restore changed %+v, %v", again, err)
	}
}

func TestRestoreConfiguration_Refusals(t *testing.T) {
	ctx := withTenantCtx(t.Context(), "t-1")
	write := []string{"agents:types:read", "agents:types:write"}
	for name, tc := range map[string]struct {
		granted []string
		digest  string
		declare bool
		want    error
	}{
		"a version of no run of this agent": {write, "of-another-agent", false, ErrNotFound},
		"content that was not kept":         {write, "d0", false, errConfigNotKept},
		"no right to change the agent":      {write[:1], "d1", false, ErrIdentityModeWriteForbidden},
		"an agent of a repository":          {write, "d1", true, declarative.ErrManagedByResource},
	} {
		t.Run(name, func(t *testing.T) {
			svc, repo, at := versionedAgent(t, tc.granted...)
			if tc.declare {
				at.Source = declarative.SourceDeclared
				repo.agentTypes[at.ID] = &at
			}
			if _, err := svc.RestoreConfiguration(ctx, at.ID, tc.digest); !errors.Is(err, tc.want) {
				t.Errorf("got %v, want %v", err, tc.want)
			}
			if got := repo.agentTypes[at.ID].SystemPrompt; got != "New." {
				t.Errorf("a refused restore changed the instructions to %q", got)
			}
		})
	}
}

// The instructions belong to the agent, so who may read its runs alone is not shown them.
func TestRunConfiguration_NeedsTheAgent(t *testing.T) {
	for name, tc := range map[string]struct {
		granted []string
		want    int
	}{
		"runs and agent": {[]string{"agents:runs:read", "agents:types:read"}, http.StatusOK},
		"runs alone":     {[]string{"agents:runs:read"}, http.StatusNotFound},
		"agent alone":    {[]string{"agents:types:read"}, http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			f, repo, _, _ := newTestServiceWithEval(t, &scopedEvaluator{granted: tc.granted})
			at := seedModeAgentType(t, repo, IdentityModeAutonomous)
			seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateCompleted, AgentConfig: new("d1")})
			f.run.SetConfigStore(&memConfigs{kept: map[string][]byte{"d1": []byte(`{"system_prompt":"Keep it short."}`)}})
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/api/v1/runs/run-1/configuration", http.NoBody).WithContext(withTenantCtx(t.Context(), "t-1"))
			r.SetPathValue("id", "run-1")
			(&Controller{runs: f.run, logger: f.run.logger}).handleRunConfiguration(w, r)
			if w.Code != tc.want || strings.Contains(w.Body.String(), "Keep it short.") != (tc.want == http.StatusOK) {
				t.Errorf("status %d, body %s", w.Code, w.Body)
			}
		})
	}
}
