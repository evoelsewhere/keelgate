package agents

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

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
