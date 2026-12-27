package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// fillSpec sets every field below v to a value of its own that is not zero.
func fillSpec(v reflect.Value, n *int) {
	*n++
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fillSpec(v.Elem(), n)
	case reflect.Struct:
		for _, field := range v.Fields() {
			fillSpec(field, n)
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		for i := range v.Len() {
			fillSpec(v.Index(i), n)
		}
	case reflect.String:
		v.SetString(fmt.Sprintf("text-%03d", *n))
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int32, reflect.Int64:
		v.SetInt(int64(*n))
	case reflect.Float64:
		v.SetFloat(float64(*n) + 0.5)
	default:
		panic("fillSpec does not know " + v.Type().String())
	}
}

// into copies the fields that two types name alike, as a row is made of its request.
func into(t *testing.T, from, to any) {
	t.Helper()
	raw, err := json.Marshal(from)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, to); err != nil {
		t.Fatal(err)
	}
}

// A field that is added to a resource and forgotten in the export fails here.
func TestExport_SaysEveryFieldOfAnAgent(t *testing.T) {
	var want v1alpha1.AgentSpec
	n := 0
	fillSpec(reflect.ValueOf(&want).Elem(), &n)
	// These have words of their own.
	want.Model.RunChoice, want.Connectivity.Mode, want.Environments[1].Default = "fixed", "whitelist", false
	want.MCPTools[0].Server, want.MCPTools[1].Server = "docs", "tracker"
	envs := []AgentEnvironment{{EnvironmentID: "e-1", IsDefault: true}, {EnvironmentID: "e-2"}}
	var at AgentType
	into(t, agentCreateRequest("po", want, envs), &at)
	got, unsaid := agentAsSpec(at, map[string]string{"e-1": want.Environments[0].Name, "e-2": want.Environments[1].Name})
	if unsaid != "" || !reflect.DeepEqual(got, want) {
		t.Errorf("came back as %+v, want %+v (%s)", got, want, unsaid)
	}
}

func TestExport_SaysEveryFieldOfAnEnvironment(t *testing.T) {
	var want v1alpha1.EnvironmentSpec
	n := 0
	fillSpec(reflect.ValueOf(&want).Elem(), &n)
	var env Environment
	into(t, environmentRequest("dev", want), &env)
	if got := environmentAsSpec(env); !reflect.DeepEqual(got, want) {
		t.Errorf("came back as %+v, want %+v", got, want)
	}
}

// An agent with nothing set is written without empty fields, and what a file cannot say is said to the person.
func TestExport_OfAnAgent(t *testing.T) {
	plain := AgentType{Name: "PO", Slug: "po", Framework: "claude-code", ModelID: new("anthropic/sonnet"), Connectivity: Connectivity{Mode: ConnectivityNone}, Budget: &AgentBudget{},
		GrantScopes: deriveInferenceScopes("anthropic/sonnet")}
	spec, unsaid := agentAsSpec(plain, nil)
	raw, err := json.Marshal(spec)
	if want := `{"displayName":"PO","framework":"claude-code","identityMode":"autonomous","model":{"family":"anthropic","name":"sonnet"}}`; err != nil || unsaid != "" || string(raw) != want {
		t.Errorf("spec = %s, %s, %v", raw, unsaid, err)
	}
	for want, scopes := range map[string][]string{
		"agents:runs:read": {"agents:runs:read", "inference:anthropic:sonnet:use", "inference:invoke"},
		"inference:invoke,inference:anthropic:sonnet:use,inference:openai:big:use": {"inference:invoke", "inference:anthropic:sonnet:use", "inference:openai:big:use"},
	} {
		at := plain
		at.GrantScopes = scopes
		if spec, _ = agentAsSpec(at, nil); strings.Join(spec.Scopes, ",") != want {
			t.Errorf("scopes = %v, want %s", spec.Scopes, want)
		}
	}
	for says, change := range map[string]func(*AgentType){
		"no model":   func(at *AgentType) { at.ModelID = nil },
		"every tool": func(at *AgentType) { at.MCPTools = []string{"mcp:docs:use"} },
	} {
		at := plain
		change(&at)
		if _, unsaid = agentAsSpec(at, nil); !strings.Contains(unsaid, says) {
			t.Errorf("%s = %q", says, unsaid)
		}
	}
}

// A change of a declared agent is told as its resource before and after, and the agent stays as it is.
func TestChange_OfAnAgent(t *testing.T) {
	ctx := t.Context()
	_, repo, counting := newAgentApplier()
	for id, env := range repo.envs {
		env.Slug = id
	}
	writer := &budgetWriter{countingWriter: counting}
	a := NewAgentApplier(slugStore{repo}, writer)
	res, err := a.Apply(ctx, item(t, "code-reviewer", "uid-1", 1, agentSpec(), agentRefs))
	if err != nil || res.Outcome != declarative.OutcomeProjected {
		t.Fatalf("apply = %+v, %v", res, err)
	}
	waitActive(t, repo, res.ID)
	for name, tc := range map[string]struct {
		request, says, field, value string
	}{
		"its model":         {`{"model_id":"anthropic/haiku"}`, "", "model", `{"family":"anthropic","name":"haiku"}`},
		"its name":          {`{"name":"Reviewer"}`, "", "displayName", `"Reviewer"`},
		"its environments":  {`{"environments":[{"environment_id":"env-go-2","is_default":true}]}`, "", "environments", `[{"default":true,"name":"env-go-2"}]`},
		"its tools":         {`{"mcp_tools":["mcp:github:list_prs:use"]}`, "", "mcpTools", `[{"server":"github","tools":["list_prs"]}]`},
		"a wrong guardrail": {`{"max_concurrent_runs":-1}`, "max_concurrent_runs", "", ""},
		"another factory":   {`{"factory_id":"f-2"}`, "stays in its factory", "", ""},
		"no update":         {`[]`, "not an update of an agent", "", ""},
	} {
		out, err := a.Change(ctx, applierTenant, res.ID, declarative.Change{Request: json.RawMessage(tc.request)})
		if err != nil || (out.Problem == "") != (tc.says == "") || !strings.Contains(out.Problem, tc.says) {
			t.Errorf("%s: %+v, %v", name, out, err)
			continue
		}
		if tc.says != "" {
			continue
		}
		var before, after map[string]json.RawMessage
		if json.Unmarshal(out.Before.Spec, &before) != nil || json.Unmarshal(out.After.Spec, &after) != nil {
			t.Fatalf("%s: %s", name, out.After.Spec)
		}
		var got, want any
		_, _ = json.Unmarshal(after[tc.field], &got), json.Unmarshal([]byte(tc.value), &want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %s", name, after[tc.field])
		}
		delete(before, tc.field)
		delete(after, tc.field)
		if !reflect.DeepEqual(before, after) {
			t.Errorf("%s changed more: %s", name, out.After.Spec)
		}
	}
	if at := repo.agentTypes[res.ID]; at.Name != "Code reviewer" || *at.ModelID != "anthropic/sonnet" {
		t.Errorf("the agent changed: %+v", at)
	}
	if _, err = a.Change(ctx, "another", res.ID, declarative.Change{Request: json.RawMessage(`{}`)}); !errors.Is(err, declarative.ErrNoItem) {
		t.Errorf("of another tenant = %v", err)
	}
}

// Every field that an update of an agent can have reaches the file, or is refused with a reason. One that is added to the update
// and forgotten in ApplyForFile fails here.
func TestChange_HasEveryFieldOfAnUpdate(t *testing.T) {
	values := map[string]string{
		"name": `"New"`, "description": `"New"`, "system_prompt": `"New"`, "framework": `"codex"`, "max_concurrent_runs": `9`, "idle_timeout_secs": `900`,
		"model_id": `"anthropic/haiku"`, "reasoning_effort": `"high"`, "run_model_choice": `"fixed"`, "guardrails": `{"repeated_call_warn":3}`, "grant_scopes": `["usage:read"]`,
		"budget": `{"limit_usd":5}`, "connectivity": `{"mode":"whitelist","hosts":["example.com"]}`, "connectors": `[{"connection":"github","actions":["contents:read"]}]`,
		"mcp_tools": `["mcp:github:list_prs:use"]`, "environments": `[{"environment_id":"env-go-2","is_default":true}]`, "bundles": `["go-style"]`, "repository_content": `false`,
		"factory_id": `"f-2"`, "identity_mode": `"delegated"`,
	}
	// Why a version is saved past the gate says nothing of the agent.
	noChange := []string{"untried_reason"}
	for field := range reflect.TypeFor[UpdateAgentTypeRequest]().Fields() {
		key := field.Tag.Get("json")
		if !field.IsExported() || key == "-" || slices.Contains(noChange, key) {
			continue
		}
		_, repo, writer := newAgentApplier()
		for id, env := range repo.envs {
			env.Slug = id
		}
		a := NewAgentApplier(slugStore{repo}, writer)
		res, err := a.Apply(t.Context(), item(t, "code-reviewer", "uid-1", 1, agentSpec(), agentRefs))
		if err != nil {
			t.Fatal(err)
		}
		waitActive(t, repo, res.ID)
		out, err := a.Change(t.Context(), applierTenant, res.ID, declarative.Change{Request: json.RawMessage(`{"` + key + `":` + values[key] + `}`)})
		if err != nil || out.Problem == "" && string(out.Before.Spec) == string(out.After.Spec) {
			t.Errorf("a change of %s to %s is lost: %v", key, values[key], err)
		}
	}
}
