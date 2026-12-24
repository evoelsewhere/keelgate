package agents

import (
	"slices"
	"testing"
	"time"
)

func TestHandedOver(t *testing.T) {
	github := func(name string) *RunSender { return &RunSender{Name: name, Provider: "github"} }
	for name, tc := range map[string]struct {
		by   *StartedByTrigger
		want bool
	}{
		"a person started it in the console":  {nil, false},
		"a person's comment":                  {&StartedByTrigger{TriggerKind: "webhook", Sender: github("octocat")}, false},
		"a label that the App set":            {&StartedByTrigger{TriggerKind: "webhook", Sender: github("acme-agents[bot]")}, true},
		"a platform event":                    {&StartedByTrigger{TriggerKind: "event"}, true},
		"a schedule":                          {&StartedByTrigger{TriggerKind: "scheduled"}, false},
		"a chat name that only looks like it": {&StartedByTrigger{TriggerKind: "webhook", Sender: &RunSender{Name: "x[bot]", Provider: "slack"}}, false},
	} {
		if got := tc.by.handedOver(); got != tc.want {
			t.Errorf("%s: handedOver = %v, want %v", name, got, tc.want)
		}
	}
}

func handoffIDs(hs []RunHandoff) []string {
	ids := []string{}
	for _, h := range hs {
		ids = append(ids, h.RunID)
	}
	return ids
}

// A page's run names the runs that went on with its work, up to the next run that a person started. The page's agent
// filter does not hide them, and a run the caller may not read stays out.
func TestListRuns_Handoffs(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:desk:read", "agents:runs:writer:read"}})
	for _, slug := range []string{"desk", "writer", "secret"} {
		seedAgentType(t, repo, AgentType{ID: "at-" + slug, TenantID: "t1", Slug: slug})
	}
	start := time.Now().Add(-time.Hour)
	run := func(id, slug string, minutes int, over bool) Run {
		return Run{ID: id, TenantID: "t1", AgentTypeID: "at-" + slug, AgentSlug: slug, State: RunStateCompleted, LinkChainID: "c1",
			CreatedAt: start.Add(time.Duration(minutes) * time.Minute), HandedOver: over}
	}
	chain := []Run{
		run("asked", "desk", 0, false),
		run("spec", "writer", 1, true),
		run("hidden", "secret", 2, true),
		run("spec-again", "writer", 3, true),
		run("asked-again", "desk", 4, false),
		run("more", "writer", 5, true),
	}
	for _, r := range chain {
		seedRun(t, repo, r)
	}
	seedRun(t, repo, Run{ID: "alone", TenantID: "t1", AgentTypeID: "at-desk", State: RunStateCompleted, CreatedAt: start})
	reader := &fakeLinkChainReader{runs: chain}
	svc.run.SetLinkChainReader(reader)

	page, err := svc.run.ListRuns(patCtx("t1"), []string{"at-desk"}, RunListQuery{Limit: 10})
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	got := map[string][]string{}
	for _, r := range page.Runs {
		got[r.ID] = handoffIDs(r.HandedTo)
	}
	want := map[string][]string{"asked": {"spec", "spec-again"}, "asked-again": {"more"}, "alone": {}}
	if len(got) != len(want) {
		t.Fatalf("runs = %v, want %v", got, want)
	}
	for id, ids := range want {
		if !slices.Equal(got[id], ids) {
			t.Errorf("%s handed to %v, want %v", id, got[id], ids)
		}
	}
	if len(reader.scope.OnlyAgentTypeIDs) != 0 {
		t.Errorf("the chain read kept the page's agent filter %v", reader.scope.OnlyAgentTypeIDs)
	}

	open, err := svc.run.LinkChain(patCtx("t1"), "asked")
	if err != nil || !slices.Equal(handoffIDs(open.Runs[0].HandedTo), []string{"spec", "spec-again"}) {
		t.Errorf("LinkChain(asked) handed to %v, %v", handoffIDs(open.Runs[0].HandedTo), err)
	}
}

// A page without a chain costs no read.
func TestListRuns_NoHandoffRead(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:read"}})
	seedRun(t, repo, Run{ID: "alone", TenantID: "t1", AgentTypeID: "at-auto", State: RunStateCompleted})
	reader := &fakeLinkChainReader{}
	svc.run.SetLinkChainReader(reader)
	if _, err := svc.run.ListRuns(patCtx("t1"), nil, RunListQuery{Limit: 10}); err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if reader.read {
		t.Error("read the chains of a page that has none")
	}
}

// One label can start two agents. Neither took over from the other, and both hand over to what follows.
func TestHandoffs_RunsOfOneEvent(t *testing.T) {
	start := time.Now()
	run := func(id, delivery string, minutes int) Run {
		return Run{ID: id, CreatedAt: start.Add(time.Duration(minutes) * time.Minute), HandedOver: true, StartedBy: &StartedByTrigger{DeliveryID: delivery}}
	}
	chain := []Run{run("build", "d1", 0), run("verify", "d2", 1), run("risk", "d2", 1), run("qa", "d3", 2)}
	for id, want := range map[int][]string{0: {"verify", "risk", "qa"}, 1: {"qa"}, 2: {"qa"}} {
		if id == 1 {
			// They start in the same moment, so the id decides their order.
			slices.Reverse(chain[1:3])
		}
		if got := handoffIDs(handoffsAfter(&chain[id], chain)); !slices.Equal(got, want) {
			t.Errorf("%s handed to %v, want %v", chain[id].ID, got, want)
		}
	}
}
