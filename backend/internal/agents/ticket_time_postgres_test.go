package agents

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// spanRun makes an ended run of a ticket from its minute from to its minute to, at work from the start, with an event for each
// change.
func (b *ticketBoard) spanRun(name, agentID string, from, to int, changes []stateChange, sources ...RunSource) string {
	b.t.Helper()
	ctx := context.Background()
	id := b.run(name, agentID, RunStateCompleted, from, "", sources...)
	if _, err := b.r.pool.Exec(ctx, `UPDATE runs SET completed_at = $2, updated_at = $2 WHERE id = $1`, id, b.at(to)); err != nil {
		b.t.Fatal(err)
	}
	for _, c := range changes {
		payload, err := json.Marshal(runStatePayload{State: c.State})
		if err != nil {
			b.t.Fatal(err)
		}
		at := b.started.Add(c.At.Sub(clockZero))
		if _, err := b.r.AppendRunEvent(ctx, RunEvent{RunID: id, EventType: "run_state", Payload: payload, CreatedAt: at}); err != nil {
			b.t.Fatal(err)
		}
	}
	return id
}

func (b *ticketBoard) at(n int) time.Time { return b.started.Add(time.Duration(n) * time.Minute) }

// The time of a ticket under the tickets page's scope: the runs of its chain the caller may read, with the events of each,
// and only that there are others.
func TestPostgres_TicketTime(t *testing.T) {
	b := newTicketBoard(t)
	ctx := context.Background()
	build := seedRunAgentType(t, b.r, b.tenant, IdentityModeAutonomous)
	secret := seedRunAgentType(t, b.r, b.tenant, IdentityModeAutonomous)

	first := b.spanRun("first", build.ID, 0, 30, changed(RunStateActive, 0, RunStateIdle, 10, RunStateCompleted, 30), issueNo(1))
	again := b.spanRun("again", build.ID, 130, 150, changed(RunStateActive, 130, RunStateCompleted, 150), issueNo(1))
	b.spanRun("hidden", secret.ID, 40, 100, changed(RunStateActive, 40, RunStateCompleted, 100), issueNo(1))
	gone := b.spanRun("deleted", build.ID, 200, 300, changed(RunStateActive, 200), issueNo(1))
	b.spanRun("another ticket", build.ID, 0, 500, changed(RunStateActive, 0), issueNo(2))
	alone := b.spanRun("alone", build.ID, 0, 5, nil, issueNo(3))
	if _, err := b.r.pool.Exec(ctx, `UPDATE runs SET deleted_at = now() WHERE id = $1`, gone); err != nil {
		t.Fatal(err)
	}
	// An event of another kind says nothing of the state.
	if _, err := b.r.AppendRunEvent(ctx, RunEvent{RunID: first, EventType: "message", Payload: json.RawMessage(`{"state":"active"}`), CreatedAt: b.at(20)}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.r.pool.Exec(ctx, `UPDATE runs SET rerun_of = $2 WHERE id = $1`, again, first); err != nil {
		t.Fatal(err)
	}
	ticket := reread(t, b.r, first).LinkChainID

	mine := RunScope{AgentTypeIDs: []string{build.ID}, Vis: RunVisibility{SeeAll: true}}
	all := RunScope{AgentTypeIDs: []string{build.ID, secret.ID}, Vis: RunVisibility{SeeAll: true}}
	read := func(scope RunScope, ticket string, limit int) ([]timedRun, bool) {
		t.Helper()
		runs, hidden, err := b.r.ticketTimedRuns(ctx, b.tenant, scope, ticket, limit)
		if err != nil {
			t.Fatalf("ticketTimedRuns: %v", err)
		}
		return runs, hidden
	}

	runs, hidden := read(mine, ticket, 10)
	if len(runs) != 2 || runs[0].ID != again || runs[0].RerunOf != first || runs[1].ID != first || !hidden {
		t.Fatalf("runs = %+v, hidden %v, want the two readable ones, newest first", runs, hidden)
	}
	if c := runs[1].Changes; len(c) != 3 || c[1].State != RunStateIdle || !c[1].At.Equal(b.at(10)) {
		t.Errorf("changes = %+v, want the three run_state events in order", c)
	}
	runs[0], runs[1] = runs[1], runs[0]
	got := timeOfTicket(runs, time.Now())
	if inMinutes(got.TimeParts) != [5]int64{0, 0, 30, 20, 0} || got.WallMs != 150*60_000 || got.BetweenRunsMs != 100*60_000 ||
		agentWords(got.Agents) != build.Slug+" 2 1" || flagWords(got.Flags) != "mostly_between_runs" {
		t.Errorf("time = %+v", got)
	}

	if runs, hidden = read(all, ticket, 10); len(runs) != 3 || hidden {
		t.Errorf("with every agent in scope: %d runs, hidden %v, want 3 and none", len(runs), hidden)
	}
	if runs, _ = read(all, ticket, 1); len(runs) != 1 || runs[0].ID != again {
		t.Errorf("newest run = %+v", runs)
	}
	if runs, hidden = read(mine, alone, 10); len(runs) != 1 || hidden || len(runs[0].Changes) != 0 {
		t.Errorf("a run in no chain = %+v, hidden %v", runs, hidden)
	}
	if runs, _ = read(RunScope{Vis: RunVisibility{SeeAll: true}}, ticket, 10); len(runs) != 0 {
		t.Errorf("runs with no agent in scope = %d", len(runs))
	}
	if runs, _, err := b.r.ticketTimedRuns(ctx, b.tenant+"-other", all, ticket, 10); err != nil || len(runs) != 0 {
		t.Errorf("runs of another tenant = %d, %v", len(runs), err)
	}
}
