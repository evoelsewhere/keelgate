package repoimport

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

const commented = `# The desk of the team.
` + head + `kind: Agent
metadata:
  name: po # the product owner

spec:
  # What people see.
  displayName: PO

  # Keep this short.
  systemPrompt: |
    # Role
    You write the spec.

    # Rules
  model:
    family: anthropic # we have a contract
    name: sonnet

  connectors:
  # Reads the issues.
  - connection: github
    actions: [issues:read]
  - connection: jira
    actions: [issues:read] # never writes
  scopes:
    - agents:runs:read
    # For the report.
    - usage:read
  environments: [{name: dev}]
  # The end.
---
` + env

func diffLines(a, b string) (gone, came []string) {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	for _, l := range x {
		if !slices.Contains(y, l) {
			gone = append(gone, l)
		}
	}
	for _, l := range y {
		if !slices.Contains(x, l) {
			came = append(came, l)
		}
	}
	return gone, came
}

func TestEdit_ChangesOnlyTheLinesOfAField(t *testing.T) {
	before := `{"displayName":"PO","systemPrompt":"# Role\nYou write the spec.\n\n# Rules\n","model":{"family":"anthropic","name":"sonnet"},"connectors":[{"connection":"github","actions":["issues:read"]},{"connection":"jira","actions":["issues:read"]}],"scopes":["agents:runs:read","usage:read"],"maxConcurrentRuns":2}`
	for name, tc := range map[string]struct {
		from, to   string
		gone, came []string
	}{
		"a word":                    {`"displayName":"PO"`, `"displayName":"Owner"`, []string{"  displayName: PO"}, []string{"  displayName: Owner"}},
		"a word that YAML changes":  {`"displayName":"PO"`, `"displayName":"Yes"`, []string{"  displayName: PO"}, []string{`  displayName: "Yes"`}},
		"a text of several lines":   {`# Rules\n`, `# Rules\nBe kind.\n`, nil, []string{"    Be kind."}},
		"a field in a field":        {`"name":"sonnet"`, `"name":"haiku"`, []string{"    name: sonnet"}, []string{"    name: haiku"}},
		"a new field":               {`"scopes"`, `"idleTimeoutSecs":60,"scopes"`, nil, []string{"  idleTimeoutSecs: 60"}},
		"a new field in a field":    {`"name":"sonnet"`, `"name":"sonnet","reasoningEffort":"high"`, nil, []string{"    reasoningEffort: high"}},
		"one more in a list":        {`"usage:read"]`, `"usage:read","events:read"]`, nil, []string{"    - events:read"}},
		"one less in a list":        {`"agents:runs:read",`, ``, []string{"    - agents:runs:read"}, nil},
		"an item of a list":         {`"jira","actions":["issues:read"]`, `"jira","actions":["issues:read","issues:write"]`, []string{"    actions: [issues:read] # never writes"}, []string{"    actions:", "      - issues:read", "      - issues:write"}},
		"a list that goes":          {`"scopes":["agents:runs:read","usage:read"],`, ``, []string{"  scopes:", "    - agents:runs:read", "    # For the report.", "    - usage:read"}, nil},
		"what the file did not say": {`"maxConcurrentRuns":2`, `"maxConcurrentRuns":3`, nil, []string{"  maxConcurrentRuns: 3"}},
	} {
		for eol, content := range map[string]string{"unix": commented, "windows": strings.ReplaceAll(commented, "\n", "\r\n")} {
			s, err := ReadSource(open(t, file{"keelgate.yml", index}, file{"keelgate/all.yaml", content}))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(before, tc.from) {
				t.Fatalf("%s: %s is not there", name, tc.from)
			}
			path, got, err := s.Edit(declarative.KindAgents, "po", json.RawMessage(before), json.RawMessage(strings.Replace(before, tc.from, tc.to, 1)))
			if err != nil || path != "keelgate/all.yaml" {
				t.Errorf("%s, %s: %q, %v", name, eol, path, err)
				continue
			}
			if eol == "windows" && strings.Count(string(got), "\n") != strings.Count(string(got), "\r\n") {
				t.Errorf("%s mixes the ends of lines", name)
			}
			gone, came := diffLines(commented, strings.ReplaceAll(string(got), "\r\n", "\n"))
			if !slices.Equal(gone, tc.gone) || !slices.Equal(came, tc.came) {
				t.Errorf("%s, %s: gone %q, came %q", name, eol, gone, came)
			}
		}
	}
}

// What somebody else changed in the file stays, and a file that is not written line by line is written anew.
func TestEdit_OnAnotherFile(t *testing.T) {
	from, to := json.RawMessage(`{"displayName":"PO","model":{"family":"anthropic","name":"sonnet"}}`), json.RawMessage(`{"displayName":"Owner","model":{"family":"anthropic","name":"sonnet"}}`)
	for name, content := range map[string]string{
		"moved on":    head + "kind: Agent\nmetadata: {name: po}\nspec:\n  displayName: PO\n  description: Theirs\n  model:\n    family: anthropic\n    name: opus\n",
		"in one line": "# Ours.\n" + head + "kind: Agent\nmetadata: {name: po}\nspec: {displayName: PO, description: Theirs, model: {family: anthropic, name: opus}}\n---\n" + env,
	} {
		s, err := ReadSource(open(t, file{"keelgate.yml", index}, file{"keelgate/a.yaml", content}))
		if err != nil {
			t.Fatal(err)
		}
		_, got, err := s.Edit(declarative.KindAgents, "po", from, to)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, want := range []string{"Owner", "Theirs", "opus"} {
			if !strings.Contains(string(got), want) {
				t.Errorf("%s lost %s:\n%s", name, want, got)
			}
		}
		if name == "in one line" && (!strings.Contains(string(got), "# Ours.") || !strings.Contains(string(got), "kind: Environment")) {
			t.Errorf("the rest of the file is gone:\n%s", got)
		}
	}
}

func TestEdit_Refuses(t *testing.T) {
	s, err := ReadSource(open(t, file{"keelgate.yml", index}, file{"keelgate/all.yaml", commented}))
	if err != nil {
		t.Fatal(err)
	}
	same := json.RawMessage(`{"displayName":"PO"}`)
	for name, tc := range map[string]struct {
		kind, item, to string
		want           error
	}{
		"nothing":            {declarative.KindAgents, "po", `{"displayName":"PO"}`, ErrSame},
		"as it is there":     {declarative.KindAgents, "po", `{"displayName":"PO","environments":[{"name":"dev"}]}`, ErrSame},
		"an agent that left": {declarative.KindAgents, "gone", `{"displayName":"X"}`, ErrNoResource},
		"a kind of none":     {"secrets", "po", `{"displayName":"X"}`, ErrNoResource},
	} {
		if _, _, err := s.Edit(tc.kind, tc.item, same, json.RawMessage(tc.to)); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// What an import would refuse is not written.
	if _, _, err := s.Edit(declarative.KindAgents, "po", same, json.RawMessage(`{"displayName":""}`)); err == nil {
		t.Error("an empty name was written")
	}
}

// A file says nothing of a default, and an import fills it in. That is no reason to refuse the change.
func TestEdit_OfAFieldWithADefault(t *testing.T) {
	const base = `"displayName":"PO","framework":"claude-code","identityMode":"autonomous","model":{"family":"anthropic","name":"sonnet"}`
	const spec = head + "kind: Agent\nmetadata: {name: po}\nspec:\n  # The person.\n  displayName: PO\n\n  model: {family: anthropic, name: sonnet}\n"
	for name, tc := range map[string]struct{ says, from, to, want string }{
		"no budget":      {"  budget:\n    limitUSD: 5\n", `,"budget":{"limitUSD":5,"resetCadence":"monthly"}`, `,"budget":{}`, "  budget: {}\n"},
		"per run only":   {"  budget:\n    limitUSD: 5\n", `,"budget":{"limitUSD":5,"resetCadence":"monthly"}`, `,"budget":{"perRunLimitUSD":1}`, "  budget:\n    perRunLimitUSD: 1\n"},
		"a first budget": {"", ``, `,"budget":{"perRunLimitUSD":1}`, "  budget:\n    perRunLimitUSD: 1\n"},
	} {
		s, err := ReadSource(open(t, file{"keelgate.yml", index}, file{"keelgate/a.yaml", spec + tc.says}))
		if err != nil {
			t.Fatal(err)
		}
		_, got, err := s.Edit(declarative.KindAgents, "po", json.RawMessage(`{`+base+tc.from+`}`), json.RawMessage(`{`+base+tc.to+`}`))
		if err != nil || string(got) != spec+tc.want {
			t.Errorf("%s: %v\n%s", name, err, got)
		}
	}
}

// What somebody changed in a list of the branch stays beside what the change does to the same list.
func TestEdit_MergesLists(t *testing.T) {
	const base = `{"displayName":"PO","framework":"claude-code","identityMode":"autonomous","model":{"family":"anthropic","name":"sonnet"}`
	const spec = head + "kind: Agent\nmetadata: {name: po}\nspec:\n  displayName: PO\n  model: {family: anthropic, name: sonnet}\n"
	for name, tc := range map[string]struct{ says, from, to, want string }{
		"plain values": {
			"  scopes:\n    # Theirs.\n    - theirs:read\n    - a:read\n", `,"scopes":["a:read","gone:write","b:read"]`, `,"scopes":["gone:write","b:read","new:read"]`,
			"  scopes:\n    # Theirs.\n    - theirs:read\n    - new:read\n",
		},
		"the last value of ours": {"  scopes: [a:read, theirs:read]\n", `,"scopes":["a:read"]`, ``, "  scopes:\n    - theirs:read\n"},
		"objects by their key": {
			"  mcpTools:\n    - server: docs\n      tools: [read, theirs]\n    - server: other\n      tools: [x]\n",
			`,"mcpTools":[{"server":"docs","tools":["read"]},{"server":"gone","tools":["y"]}]`, `,"mcpTools":[{"server":"docs","tools":["read","write"]},{"server":"gone","tools":["y"]},{"server":"new","tools":["z"]}]`,
			"  mcpTools:\n    - server: docs\n      tools:\n        - read\n        - theirs\n        - write\n    - server: other\n      tools: [x]\n    - server: new\n      tools:\n        - z\n",
		},
	} {
		s, err := ReadSource(open(t, file{"keelgate.yml", index}, file{"keelgate/a.yaml", spec + tc.says}))
		if err != nil {
			t.Fatal(err)
		}
		_, got, err := s.Edit(declarative.KindAgents, "po", json.RawMessage(base+tc.from+`}`), json.RawMessage(base+tc.to+`}`))
		if err != nil || string(got) != spec+tc.want {
			t.Errorf("%s: %v\n%s", name, err, got)
		}
	}
}

// The only environment of an agent is its default one, whether or not the file says so. With another one it has to.
func TestEdit_AddsAnEnvironment(t *testing.T) {
	const base = `{"displayName":"PO","framework":"claude-code","identityMode":"autonomous","model":{"family":"anthropic","name":"sonnet"},"environments":[{"name":"dev","default":true}`
	s, err := ReadSource(open(t, file{"keelgate.yml", index}, file{"keelgate/a.yaml", agent}, file{"keelgate/b.yaml", env + "---\n" + strings.Replace(env, "name: dev", "name: go", 1)}))
	if err != nil {
		t.Fatal(err)
	}
	path, got, err := s.Edit(declarative.KindAgents, "po", json.RawMessage(base+`]}`), json.RawMessage(base+`,{"name":"go"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	s.files[path] = got
	spec, err := s.specOf(declarative.KindAgents, "po")
	raw, _ := json.Marshal(spec["environments"])
	if err != nil || string(raw) != `[{"default":true,"name":"dev"},{"name":"go"}]` {
		t.Errorf("environments = %s, %v\n%s", raw, err, got)
	}
}

func TestEdit_SaysWhenItCannot(t *testing.T) {
	for name, fields := range map[string]string{
		"a name that another field repeats":     "  displayName: &n PO\n  description: *n\n",
		"a line separator that one parser ends": "  displayName: PO\n  # one \u2028two\n",
	} {
		content := head + "kind: Agent\nmetadata: {name: po}\nspec:\n" + fields + "  model: {family: anthropic, name: sonnet}\n"
		s, err := ReadSource(open(t, file{"keelgate.yml", index}, file{"keelgate/a.yaml", content}))
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = s.Edit(declarative.KindAgents, "po", json.RawMessage(`{"displayName":"PO"}`), json.RawMessage(`{"displayName":"Owner"}`))
		if !errors.Is(err, ErrNotWritten) {
			t.Errorf("%s = %v", name, err)
		}
	}
}

// Items that nothing tells apart are not merged, and the change has the whole list.
func TestMergedList_WithoutAKey(t *testing.T) {
	item := func(name string) any { return map[string]any{"title": name} }
	if out, ok := mergedList([]any{item("theirs")}, []any{item("a")}, []any{item("b")}); ok {
		t.Errorf("merged = %v", out)
	}
	if got := mergedValue([]any{item("theirs")}, []any{item("a")}, []any{item("b")}); !reflect.DeepEqual(got, []any{item("b")}) {
		t.Errorf("value = %v", got)
	}
}
