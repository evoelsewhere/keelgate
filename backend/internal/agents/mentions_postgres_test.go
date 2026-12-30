package agents

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The block of a run's first message is kept for the claim, and the objects and first message of runs are read for
// mentions within the caller's scope.
func TestPostgres_Mentions(t *testing.T) {
	r, tenant := testRunRepo(t)
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	ctx := context.Background()

	run := Run{ID: uuid.NewString(), TenantID: tenant, AgentTypeID: at.ID, InitialMessage: "hi", InitialTagged: "[Tagged in this message]",
		Sources: []RunSource{{Kind: "pull_request", URL: "https://github.com/acme/api/pull/4", Label: "PR #4",
			Object: &RunObject{Key: "github:github.com/acme/api#4", Kind: "pull_request", Linkable: true}}}}
	if _, _, err := r.CreateRun(ctx, run); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if err := r.QueueRun(ctx, run.ID, time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatalf("QueueRun: %v", err)
	}
	claimed := claimOwn(t, r, tenant, time.Now().UTC())
	if len(claimed) != 1 || claimed[0].InitialTagged != run.InitialTagged || claimed[0].InitialMessage != "hi" {
		t.Fatalf("claimed = %+v", claimed)
	}

	if got, _, err := r.FirstRunMessage(ctx, run.ID); err != nil || got != "" {
		t.Errorf("first message of a run without one = %q, %v", got, err)
	}
	for _, content := range []string{"first", "second"} {
		if _, err := r.AppendRunEvent(ctx, RunEvent{RunID: run.ID, EventType: eventHumanMessage,
			Payload: []byte(`{"content":"` + content + `"}`), CreatedAt: time.Now().UTC()}); err != nil {
			t.Fatalf("AppendRunEvent: %v", err)
		}
	}
	if got, deleted, err := r.FirstRunMessage(ctx, run.ID); err != nil || got != "first" || deleted {
		t.Errorf("first message = %q, %v", got, err)
	}

	mine := RunScope{AgentTypeIDs: []string{at.ID}, Vis: RunVisibility{SeeAll: true}}
	for name, tc := range map[string]struct {
		scope  RunScope
		filter mentionObjectFilter
		want   int
	}{
		"all":         {mine, mentionObjectFilter{Limit: 8}, 1},
		"by key":      {mine, mentionObjectFilter{Key: "github:github.com/acme/api#4", Limit: 1}, 1},
		"by label":    {mine, mentionObjectFilter{Text: "pr #4", Limit: 8}, 1},
		"by wildcard": {mine, mentionObjectFilter{Text: "%zz", Limit: 8}, 0},
		"no scope":    {RunScope{Vis: RunVisibility{SeeAll: true}}, mentionObjectFilter{Limit: 8}, 0},
		"own":         {RunScope{Own: true, Vis: RunVisibility{Subject: "nobody"}}, mentionObjectFilter{Limit: 8}, 0},
	} {
		got, err := r.ListMentionObjects(ctx, tenant, tc.scope, tc.filter)
		if err != nil || len(got) != tc.want {
			t.Errorf("%s: %+v, %v; want %d", name, got, err, tc.want)
			continue
		}
		if tc.want == 1 && (got[0].url != "https://github.com/acme/api/pull/4" || got[0].label != "PR #4" || got[0].kind != "pull_request") {
			t.Errorf("%s: %+v", name, got[0])
		}
	}
}
