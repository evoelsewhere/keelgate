package repoimport

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// What is written is read back as it was, whatever the text holds.
func TestWrite_IsReadBack(t *testing.T) {
	spec := func(v any) json.RawMessage {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	flow := &Flow{Lanes: []string{"Issue"}, Steps: []FlowStep{{ID: "spec", Title: "Spec: yes", Kind: StepWork, Lane: "Issue", Agents: []string{"po"}}}}
	for _, text := range []string{
		"one line", "two\nlines", "ends with one\n", "ends with two\n\n", "  starts with spaces\nand goes on", "a tab\tand\n\ttabs", "trailing \nspace ", "true", "yes", "Off", "y", "1:20:30", "0o7", "1_000", "2026-01-01", "<<", "=", "1.0", "null", "~", "- a: b", "# no comment",
		"{{ payload.number }}", "tiếng Việt \u2028 and \U0001F680", "quotes \" and ' and \\", "\n\nstarts empty", "\x7f\u0085", "a: b\nc: |\n  d", "windows\r\nlines", "%x @y `z`", "---\nkind: Agent",
	} {
		agent := v1.AgentSpec{DisplayName: "PO", SystemPrompt: text, Framework: "claude-code", IdentityMode: "autonomous",
			Model: v1.AgentModel{ModelRef: v1.ModelRef{Family: "anthropic", Name: "sonnet"}}, Environments: []v1.AgentEnvironment{{Name: "dev"}}, Budget: &v1.AgentBudget{LimitUSD: 12.5}}
		files, _, err := Write(File{Name: "Issue: desk", Description: "Yes", Flow: flow}, "ops/agents", []Resource{
			{declarative.KindAgents, "po", spec(agent)}, {declarative.KindEnvironments, "dev", spec(v1.EnvironmentSpec{DisplayName: "Dev", SetupScript: text})},
		})
		if err != nil {
			t.Errorf("%q: %v", text, err)
			continue
		}
		var in []file
		for name, data := range files {
			in = append(in, file{name, string(data)})
		}
		b, err := Read(open(t, in...), "acme")
		if err != nil {
			t.Errorf("%q does not read: %v\n%s", text, err, files["ops/agents/agents/po.yaml"])
			continue
		}
		env, po := b.Items[0].Resource.Typed.(*v1.Environment), b.Items[1].Resource.Typed.(*v1.Agent)
		if po.Spec.SystemPrompt != text || env.Spec.SetupScript != text || po.Spec.Budget.LimitUSD != 12.5 {
			t.Errorf("%q came back as %q and %q", text, po.Spec.SystemPrompt, env.Spec.SetupScript)
		}
		if b.Name != "Issue: desk" || b.Description != "Yes" || b.Flow.Steps[0].Title != "Spec: yes" {
			t.Fatalf("file = %+v", b)
		}
	}
}

func TestWrite_IsPleasantToRead(t *testing.T) {
	raw := json.RawMessage(`{"displayName":"PO","systemPrompt":"One.\nTwo.","framework":"claude-code","identityMode":"autonomous","model":{"family":"anthropic","name":"sonnet"},"mcpTools":[{"server":"docs","tools":["read"]}]}`)
	files, _, err := Write(File{Name: "Desk"}, "", []Resource{{declarative.KindAgents, "po", raw}})
	if err != nil {
		t.Fatal(err)
	}
	const want = `apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Agent
metadata:
  name: po
spec:
  displayName: PO
  systemPrompt: |-
    One.
    Two.
  framework: claude-code
  identityMode: autonomous
  model:
    family: anthropic
    name: sonnet
  mcpTools:
    - server: docs
      tools:
        - read
`
	if got := string(files["keelgate/agents/po.yaml"]); got != want {
		t.Errorf("agent =\n%s", got)
	}
	if got := string(files["keelgate.yml"]); got != "version: 1\nname: Desk\nresources:\n  - keelgate\n" {
		t.Errorf("index =\n%s", got)
	}
}

func TestWrite_Refuses(t *testing.T) {
	for _, folder := range []string{"../up", "a/../b", ".github", "a//b", "a b", "a/.hidden"} {
		if _, err := CleanFolder(folder); !errors.Is(err, ErrInvalid) {
			t.Errorf("folder %q = %v", folder, err)
		}
	}
	for name, r := range map[string]Resource{
		"metadata.name": {declarative.KindTriggers, "My trigger", json.RawMessage(`{"kind":"manual","agent":"po","promptTemplate":"x","enabled":true}`)},
		"spec.agent":    {declarative.KindTriggers, "t", json.RawMessage(`{"kind":"manual","agnet":"po","promptTemplate":"x","enabled":true}`)},
	} {
		if problem, err := CheckResource(r); err != nil || problem == "" {
			t.Errorf("%s = %q, %v", name, problem, err)
		}
	}
}

func TestOccupied(t *testing.T) {
	for name, want := range map[string]string{"keelgate.yaml": "keelgate.yaml", "ops/x/role.yml": "ops/x/role.yml", "ops.yaml": "", "ops/README.md": "", "other/a.yaml": ""} {
		if got, err := Occupied(open(t, file{"main.go", "x"}, file{name, "x"}), "ops"); err != nil || got != want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	if !slices.Contains(fileNames, FileName) || strings.HasPrefix(DefaultFolder, ".") {
		t.Error("an export would not be read")
	}
}

// A name is as long as the console allows, in characters.
func TestWrite_ALongNameWithAccents(t *testing.T) {
	raw := json.RawMessage(`{"displayName":"PO","framework":"claude-code","identityMode":"autonomous","model":{"family":"anthropic","name":"sonnet"}}`)
	for name, ok := range map[string]bool{strings.Repeat("ử", maxName): true, strings.Repeat("ử", maxName+1): false} {
		if _, _, err := Write(File{Name: name}, "", []Resource{{declarative.KindAgents, "po", raw}}); (err == nil) != ok {
			t.Errorf("%d characters = %v", len([]rune(name)), err)
		}
	}
}
