package repoimport

import (
	"encoding/json"
	"errors"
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
