package agents

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Agents that start each other through an outside system end after 50 runs in a row. A run that a person starts, and
// runs older than a day, end the count, and nobody but an agent's work is refused.
func TestPostgres_RunLoop(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	issue := linkSource(RunSourceIssue, "github:github.com/o/r#1", true)
	start := func(sender string) (string, error) {
		run := Run{
			ID: uuid.NewString(), TenantID: tenant, AgentTypeID: at.ID, CreatedBy: "trigger:t", Sources: []RunSource{issue},
			StartedBy: &StartedByTrigger{
				TriggerID: "t", TriggerKind: "webhook", DeliveryID: uuid.NewString(),
				Sender: &RunSender{ExternalID: "1", Name: sender, Match: senderMatchNone, Provider: "github"},
			},
		}
		_, linkErr, err := r.CreateRun(ctx, run)
		if linkErr != nil {
			t.Fatalf("link: %v", linkErr)
		}
		return run.ID, err
	}
	const bot, person = "acme-agents[bot]", "octocat"
	mustStart := func(sender string, n int) {
		t.Helper()
		for i := range n {
			if _, err := start(sender); err != nil {
				t.Fatalf("start %d by %s: %v", i+1, sender, err)
			}
		}
	}
	mustRefuse := func() {
		t.Helper()
		id, err := start(bot)
		if !errors.Is(err, ErrRunLoop) {
			t.Fatalf("start by an agent's work = %v, want ErrRunLoop", err)
		}
		if _, err := r.GetRun(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("the refused run is stored: %v", err)
		}
	}

	mustStart(person, 1)
	mustStart(bot, maxHandedOverRuns)
	mustRefuse()

	mustStart(person, 1)
	mustStart(bot, maxHandedOverRuns)
	mustRefuse()

	// The oldest of the row leaves the window.
	if _, err := r.pool.Exec(ctx, `
		UPDATE runs SET created_at = created_at - make_interval(secs => $2)
		WHERE id = (SELECT id FROM runs WHERE tenant_id = $1 AND sender_name = $3 ORDER BY created_at DESC OFFSET $4 LIMIT 1)`,
		tenant, (handedOverRunWindow + time.Minute).Seconds(), bot, maxHandedOverRuns-1); err != nil {
		t.Fatal(err)
	}
	mustStart(bot, 1)

	// A chain of another object is not part of it.
	issue = linkSource(RunSourceIssue, "github:github.com/o/r#2", true)
	mustStart(bot, 2)
}

// The refusal reaches keelgate-triggers as a conflict with a reason it can tell apart.
func TestStartRunError_Loop(t *testing.T) {
	apiErr, logged := startRunError(errors.Join(errors.New("create run"), ErrRunLoop))
	if apiErr.StatusCode != 409 || apiErr.Details["reason"] != "run_loop" || apiErr.Message != ErrRunLoop.Error() || logged != nil {
		t.Errorf("error = %+v, logged %v", apiErr, logged)
	}
}
