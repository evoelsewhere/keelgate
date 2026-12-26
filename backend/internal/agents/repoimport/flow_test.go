package repoimport

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const (
	qa    = head + "kind: Agent\nmetadata: {name: qa}\nspec: {displayName: QA, model: {family: anthropic, name: sonnet}, environments: [{name: dev}]}\n"
	build = head + "kind: Trigger\nmetadata: {name: build}\nspec: {kind: scheduled, agent: po, promptTemplate: go, schedule: {cronExpression: '0 1 * * *'}}\n"
	check = head + "kind: Trigger\nmetadata: {name: check}\nspec: {kind: scheduled, agent: qa, promptTemplate: go, schedule: {cronExpression: '0 2 * * *'}}\n"
	flow  = `description: Builds a thing and checks it.
flow:
  lanes: [Work, People]
  starts:
    - title: Every night
      note: at 1
      triggers: [build]
      next: [build]
  steps:
    - id: build
      title: Build
      kind: work
      lane: Work
      agents: [po]
      next: [check]
    - id: check
      title: Check
      kind: check
      lane: Work
      description: |
        Runs the change.
        Looks for harm.
      agents: [qa]
      triggers: [check]
      next:
        - step: merge
          note: accepted
      returnsTo:
        step: build
        note: fails, twice at most
    - id: merge
      title: Merge
      kind: person
      lane: People
`
)

func readFlow(t *testing.T, extra string) (*Bundle, error) {
	t.Helper()
	return Read(open(t, file{"keelgate/all.yaml", strings.Join([]string{env, agent, qa, build, check}, "---\n")}, file{"keelgate.yml", index + extra}), "acme")
}

func TestReadFlow(t *testing.T) {
	b, err := readFlow(t, flow)
	if err != nil {
		t.Fatal(err)
	}
	if b.Description != "Builds a thing and checks it." || len(b.Flow.Steps) != 3 || !slices.Equal(b.Flow.Lanes, []string{"Work", "People"}) {
		t.Fatalf("flow = %+v", b.Flow)
	}
	s := b.Flow.Steps[1]
	if s.Description != "Runs the change. Looks for harm." || !slices.Equal(s.Next, []FlowLink{{"merge", "accepted"}}) || *s.ReturnsTo != (FlowLink{"build", "fails, twice at most"}) {
		t.Errorf("step = %+v, want its text in one line and its links", s)
	}
	if !slices.Equal(b.Flow.Steps[0].Next, []FlowLink{{Step: "check"}}) {
		t.Errorf("a plain id = %+v", b.Flow.Steps[0].Next)
	}
	// It is kept as JSON and read back.
	raw, err := json.Marshal(b.Flow)
	if err != nil {
		t.Fatal(err)
	}
	var again Flow
	if err := json.Unmarshal(raw, &again); err != nil || again.Steps[1].Next[0] != s.Next[0] || again.Starts[0].Next[0].Step != "build" {
		t.Errorf("read back = %+v, %v", again, err)
	}
	if b, err = readFlow(t, ""); err != nil || b.Flow != nil || b.Description != "" {
		t.Errorf("a file without a flow = %+v, %v", b, err)
	}
}

func TestReadFlowRefuses(t *testing.T) {
	steps := func(n int) string {
		var out strings.Builder
		out.WriteString("flow:\n  steps:\n")
		for i := range n {
			fmt.Fprintf(&out, "    - {id: s%d, title: S, kind: person}\n", i)
		}
		return out.String()
	}
	if _, err := readFlow(t, steps(maxFlowSteps)); err != nil {
		t.Errorf("as many steps as allowed = %v", err)
	}
	for name, tc := range map[string]struct {
		old, new string // what changes in flow
		file     string // or the whole of it
		says     string
	}{
		"a long description":            {file: "description: " + strings.Repeat("a", maxDescription+1) + "\n", says: "description has more than 200"},
		"no step":                       {file: "flow: {steps: []}\n", says: "there is none"},
		"too many steps":                {file: steps(maxFlowSteps + 1), says: "there are 31, and at most 30"},
		"too many lanes":                {old: "[Work, People]", new: "[Work, People, a, b, c, d, e]", says: "lanes: there are 7"},
		"an unknown field":              {old: "      title: Merge", new: "      titel: Merge", says: "titel"},
		"an unknown field of a link":    {old: "          note: accepted", new: "          when: accepted", says: "when"},
		"no id":                         {old: "id: merge", new: "id: ''", says: "step 3 has no id"},
		"an id with a space":            {old: "id: merge", new: "id: to merge", says: `the id "to merge"`},
		"an id twice":                   {old: "id: merge", new: "id: build", says: "another step has"},
		"no title":                      {old: "      title: Merge\n", says: `step "merge" has no title`},
		"a long title":                  {old: "title: Merge", new: "title: " + strings.Repeat("é", maxFlowTitle+1), says: "title of more than 40"},
		"another kind":                  {old: "kind: check", new: "kind: test", says: `the kind "test"`},
		"no lane":                       {old: "      lane: People\n", says: "has no lane"},
		"another lane":                  {old: "lane: People", new: "lane: Persons", says: `the lane "Persons"`},
		"a lane twice":                  {old: "[Work, People]", new: "[Work, People, Work]", says: "twice"},
		"a person with an agent":        {old: "      lane: People\n", new: "      lane: People\n      agents: [po]\n", says: "is a person's"},
		"no agent":                      {old: "      agents: [qa]\n", says: "names no agent"},
		"another agent":                 {old: "agents: [qa]", new: "agents: [qa, tester]", says: `the agent "tester"`},
		"an agent twice":                {old: "agents: [qa]", new: "agents: [qa, qa]", says: `"qa" twice`},
		"another trigger":               {old: "triggers: [check]", new: "triggers: [checks]", says: `the trigger "checks"`},
		"a trigger at two places":       {old: "      agents: [po]\n", new: "      agents: [po]\n      triggers: [build]\n", says: `stands at step "build" already`},
		"a trigger of no agent there":   {old: "agents: [qa]", new: "agents: [po]", says: "which starts qa and no agent that works there"},
		"next of no step":               {old: "next: [check]", new: "next: [checks]", says: `leads to "checks" in next`},
		"next twice":                    {old: "next: [check]", new: "next: [check, check]", says: `leads to "check" twice`},
		"a return to no step":           {old: "        step: build", new: "        step: builds", says: `leads to "builds" in returnsTo`},
		"a return to itself":            {old: "        step: build", new: "        step: check", says: "leads to itself"},
		"a long note":                   {old: "fails, twice at most", new: strings.Repeat("a", maxFlowNote+1), says: "note of more than 30"},
		"a circle":                      {old: "      kind: person\n", new: "      kind: person\n      next: [build]\n", says: "build, check, merge, build go in a circle"},
		"a start without a trigger":     {old: "      triggers: [build]\n", says: `start "Every night" names no trigger`},
		"a start that leads nowhere":    {old: "      next: [build]\n", says: "leads to no step"},
		"a start of an agent not there": {old: "      next: [build]\n", new: "      next: [check]\n", says: "which starts po and no agent"},
		"everything wrong is told once": {file: "flow: {steps: [{id: a, title: A, kind: work}, {id: b, title: B, kind: x}]}\n", says: "step \"a\" names no agent. Only the step of a person has none\nkeelgate.yml: flow, step \"b\" has the kind"},
		"no more than ten are told":     {file: strings.ReplaceAll(steps(12), "title: S", "title: ''"), says: "and 2 more"},
	} {
		t.Run(name, func(t *testing.T) {
			text := tc.file
			if text == "" {
				if !strings.Contains(flow, tc.old) {
					t.Fatalf("%q is not in the flow", tc.old)
				}
				text = strings.Replace(flow, tc.old, tc.new, 1)
			}
			if _, err := readFlow(t, text); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("Read = %v, want it to say %q", err, tc.says)
			}
		})
	}
}
