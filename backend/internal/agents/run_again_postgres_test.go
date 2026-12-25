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

// The second run of a delivery is stored once, whoever asks and however often, and a person's open one stands for it.
func TestPostgres_TriggerRerun(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	lost := func(delivery string) string {
		t.Helper()
		first := dedupRun(tenant, at.ID, "trig-1", delivery)
		if ins, _, err := r.CreateRun(ctx, first); err != nil || !ins {
			t.Fatalf("CreateRun = %v, %v", ins, err)
		}
		if err := r.MarkRunFailed(ctx, first.ID); err != nil {
			t.Fatal(err)
		}
		return first.ID
	}
	second := func(delivery, first string) Run {
		run := dedupRun(tenant, at.ID, "trig-1", delivery)
		run.RerunOf, run.LinkRunID, run.attempt = first, first, secondAttempt
		return run
	}

	first := lost("deliv-1")
	var wg sync.WaitGroup
	created := make(chan string, 8)
	for range cap(created) {
		wg.Go(func() {
			run := second("deliv-1", first)
			ins, _, err := r.CreateRun(ctx, run)
			if err != nil {
				t.Errorf("CreateRun: %v", err)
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
	for attempt, want := range map[int]string{1: first, 2: id} {
		if got, err := r.GetRunByDelivery(ctx, tenant, "trig-1", "deliv-1", at.ID, attempt); err != nil || got.ID != want {
			t.Errorf("attempt %d = %+v, %v; want %s", attempt, got, err, want)
		}
	}
	// It is lost too, and the delivery starts no third.
	if err := r.MarkRunFailed(ctx, id); err != nil {
		t.Fatal(err)
	}
	if ins, _, err := r.CreateRun(ctx, second("deliv-1", first)); err != nil || ins {
		t.Errorf("a third run = %v, %v; want none", ins, err)
	}

	byPerson := lost("deliv-2")
	if ins, _, err := r.CreateRun(ctx, rerunOf(tenant, at.ID, byPerson)); err != nil || !ins {
		t.Fatalf("a person's run = %v, %v", ins, err)
	}
	if ins, _, err := r.CreateRun(ctx, second("deliv-2", byPerson)); err != nil || ins {
		t.Errorf("beside a person's open run = %v, %v; want none", ins, err)
	}

	if later, err := r.HasLaterMessage(ctx, first); err != nil || later {
		t.Errorf("HasLaterMessage = %v, %v; want false", later, err)
	}
	if _, err := r.pool.Exec(ctx, `INSERT INTO run_messages (id, run_id, content) VALUES ($1, $2, 'x')`, uuid.NewString(), first); err != nil {
		t.Fatal(err)
	}
	if later, err := r.HasLaterMessage(ctx, first); err != nil || !later {
		t.Errorf("HasLaterMessage = %v, %v; want true", later, err)
	}
}

// The event of a lost run says that the platform cut it off, from the bulk end and from a session's own report.
func TestPostgres_CutOffEvent(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	active := func(instance string) string {
		t.Helper()
		run := dedupRun(tenant, at.ID, "trig-1", uuid.NewString())
		if ins, _, err := r.CreateRun(ctx, run); err != nil || !ins {
			t.Fatalf("CreateRun = %v, %v", ins, err)
		}
		if _, err := r.pool.Exec(ctx, `UPDATE runs SET state = 'active', instance_id = $2 WHERE id = $1`, run.ID, instance); err != nil {
			t.Fatal(err)
		}
		return run.ID
	}
	reported := func(payload string) string {
		id := active("")
		if _, err := r.AppendRunEvent(ctx, RunEvent{RunID: id, EventType: "run_error", Payload: []byte(payload)}); err != nil {
			t.Fatal(err)
		}
		if err := r.SetRunState(ctx, id, RunStateActive, RunStateFailed); err != nil {
			t.Fatal(err)
		}
		return id
	}
	gone, full := uuid.NewString(), uuid.NewString()
	want := map[string]string{
		active(gone): "subprocess_exit true",
		active(full): "out_of_memory false",
		reported(`{"code":"subprocess_exit","message":"m","cut_off":true}`):           "subprocess_exit true",
		reported(`{"code":"subprocess_exit","message":"m"}`):                          "subprocess_exit false",
		reported(`{"code":"sandbox_lost","message":"m","ended":true,"cut_off":true}`): "sandbox_lost true",
	}
	// The other instance is gone as well, and its runs do not take the reason of this one.
	if _, err := r.EndRunsOfInstance(withFailure(ctx, runFailure{code: "out_of_memory"}), full); err != nil {
		t.Fatal(err)
	}
	if _, err := r.EndRunsWithoutInstance(withFailure(ctx, runFailure{code: "subprocess_exit", cutOff: true}), gone); err != nil {
		t.Fatal(err)
	}
	for id, w := range want {
		var got string
		if err := r.pool.QueryRow(ctx, `
			SELECT (envelope->'data'->'entity'->>'error') || ' ' || COALESCE(envelope->'data'->'entity'->>'cut_off', 'false')
			FROM event_outbox WHERE tenant_id = $1 AND type = 'agents.run.failed.v1' AND envelope->'data'->'entity'->>'id' = $2`,
			tenant, id).Scan(&got); err != nil || got != w {
			t.Errorf("event = %q, %v; want %q", got, err, w)
		}
	}
}
