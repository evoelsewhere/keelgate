package agents

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func rerunOf(tenant, agentID, first string) Run {
	return Run{ID: uuid.NewString(), TenantID: tenant, AgentTypeID: agentID, CreatedBy: "user:1", InitialMessage: "again", RerunOf: first, LinkRunID: first}
}

func TestPostgres_RunAgain(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	first := dedupRun(tenant, at.ID, "trig-1", "deliv-1")
	first.InitialMessage, first.InitialTagged = "use @jira", "[Tagged in this message]\n- jira"
	first.Sources = []RunSource{{Kind: RunSourceIssue, URL: "https://github.com/acme/web/issues/1", Label: "web#1",
		Object: &RunObject{Key: "github:github.com/acme/web/issues/1", Kind: RunSourceIssue, Linkable: true}}}
	if ins, _, err := r.CreateRun(ctx, first); err != nil || !ins {
		t.Fatalf("CreateRun = %v, %v", ins, err)
	}

	// The tags come from the event the page shows.
	if m, err := r.FirstMessage(ctx, first.ID); err != nil || m.Content != "use @jira" || !m.Tagged || len(m.Mentions) != 0 {
		t.Errorf("before the event: %+v, %v", m, err)
	}
	payload, _ := json.Marshal(humanMessagePayload{Content: "use @jira", Mentions: []Mention{{Kind: MentionTool, ID: "mcp:jira", Label: "jira"}}})
	if _, err := r.AppendRunEvent(ctx, RunEvent{RunID: first.ID, EventType: eventHumanMessage, Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if m, err := r.FirstMessage(ctx, first.ID); err != nil || len(m.Mentions) != 1 || m.Mentions[0].ID != "mcp:jira" {
		t.Errorf("FirstMessage = %+v, %v", m, err)
	}
	if _, err := r.FirstMessage(ctx, uuid.NewString()); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown run: %v, want ErrNotFound", err)
	}
	if err := r.MarkRunFailed(ctx, first.ID); err != nil {
		t.Fatal(err)
	}

	// Many presses at once create one run.
	var wg sync.WaitGroup
	created := make(chan string, 8)
	for range cap(created) {
		wg.Go(func() {
			run := rerunOf(tenant, at.ID, first.ID)
			ins, linkErr, err := r.CreateRun(ctx, run)
			if err != nil || linkErr != nil {
				t.Errorf("CreateRun: %v, %v", err, linkErr)
			}
			if ins {
				created <- run.ID
			}
		})
	}
	wg.Wait()
	close(created)
	if len(created) != 1 {
		t.Fatalf("created %d runs, want 1", len(created))
	}
	id := <-created
	open, err := r.OpenRerun(ctx, tenant, first.ID)
	if err != nil || open.ID != id || open.RerunOf != first.ID {
		t.Fatalf("OpenRerun = %+v, %v; want %s", open, err, id)
	}
	if _, err := r.OpenRerun(ctx, "another-tenant", first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another tenant: %v, want ErrNotFound", err)
	}

	// Both runs share a link chain, and the ticket's link is inherited.
	was, err := r.GetRun(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if open.LinkChainID == "" || open.LinkChainID != was.LinkChainID {
		t.Errorf("link chains %q and %q, want one", open.LinkChainID, was.LinkChainID)
	}
	if len(open.Sources) != 1 || open.Sources[0].Origin != RunSourceInherited || open.Sources[0].FromRun != first.ID {
		t.Errorf("sources = %+v, want the ticket, inherited", open.Sources)
	}
	if open.StartedBy != nil {
		t.Errorf("started_by = %+v, want none", open.StartedBy)
	}
	var recorded string
	if err := r.pool.QueryRow(ctx, `SELECT envelope->'data'->'entity'->>'rerun_of' FROM event_outbox
		WHERE tenant_id = $1 AND type = 'agents.run.created.v1' AND envelope->'data'->'entity'->>'id' = $2`, tenant, id).Scan(&recorded); err != nil || recorded != first.ID {
		t.Errorf("created event names %q, %v; want %s", recorded, err, first.ID)
	}

	// After it ended the run can be run again once more.
	if err := r.MarkRunFailed(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := r.OpenRerun(ctx, tenant, first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("after the end: %v, want ErrNotFound", err)
	}
	if ins, _, err := r.CreateRun(ctx, rerunOf(tenant, at.ID, first.ID)); err != nil || !ins {
		t.Errorf("CreateRun after the end = %v, %v; want inserted", ins, err)
	}
}
