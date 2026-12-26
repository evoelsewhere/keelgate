package agents

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// What the page of a factory reads: only the tenant's runs of the factory's agents, in the window, each with whether the
// caller may read it.
func TestPostgres_FactoryActivity(t *testing.T) {
	b := newTicketBoard(t)
	ctx := context.Background()
	builder, tester := seedRunAgentType(t, b.r, b.tenant, IdentityModeAutonomous), seedRunAgentType(t, b.r, b.tenant, IdentityModeAutonomous)
	helper := seedRunAgentType(t, b.r, b.tenant, IdentityModeAutonomous)
	_, other := testRunRepo(t)
	stranger := seedRunAgentType(t, b.r, other, IdentityModeAutonomous)
	startLinked(t, b.r, other, stranger.ID, issueNo(1))

	started := func(id, trigger, sender string) string {
		t.Helper()
		if _, err := b.r.pool.Exec(ctx, `UPDATE runs SET trigger_id = $2, trigger_kind = 'webhook', sender_provider = 'github', sender_name = $3 WHERE id = $1`, id, trigger, sender); err != nil {
			t.Fatal(err)
		}
		return id
	}
	const day = 24 * 60
	started(b.run("build", builder.ID, RunStateCompleted, 100, "d1", issueNo(1)), "tr-build", "sam-lee")
	started(b.run("check", tester.ID, RunStateCompleted, 200, "d2", issueNo(1)), "tr-check", "example-org-agents[bot]")
	b.run("beside", helper.ID, RunStateActive, 210, "d2", issueNo(1))
	b.run("older", builder.ID, RunStateCompleted, -20*day, "d3", issueNo(2))
	b.run("too old", builder.ID, RunStateCompleted, -40*day, "d4", issueNo(3))
	b.run("old and open", builder.ID, RunStateIdle, -40*day, "d5", issueNo(4))
	b.run("by hand", builder.ID, RunStateCompleted, 300, "")

	agents := []string{builder.ID, tester.ID, stranger.ID}
	scope := RunScope{AgentTypeIDs: []string{builder.ID, helper.ID, stranger.ID}, Vis: RunVisibility{SeeAll: true}}
	runs, err := b.r.factoryRuns(ctx, b.tenant, scope, agents, b.started.Add(-6*24*time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range runs {
		line := b.names[r.ID]
		if !r.Readable {
			line += " hidden"
		}
		if r.HandedOver {
			line += " handed over"
		}
		got = append(got, line)
	}
	if want := []string{"by hand", "check hidden handed over", "build"}; !slices.Equal(got, want) {
		t.Fatalf("runs = %q, want %q", got, want)
	}
	if runs[1].Ticket != runs[2].Ticket || runs[2].TriggerID != "tr-build" || runs[2].DeliveryID != "d1" || runs[2].CompletedAt == nil {
		t.Errorf("runs of one issue = %+v and %+v", runs[1], runs[2])
	}
	if runs, err = b.r.factoryRuns(ctx, b.tenant, scope, agents, time.Time{}, 2); err != nil || len(runs) != 2 || b.names[runs[0].ID] != "by hand" {
		t.Errorf("two runs = %+v, %v, want the newest", runs, err)
	}

	s := &RunService{repo: b.r}
	s.SetTickets(b.r, fakeStages{})
	imp := &RepositoryImport{TenantID: b.tenant, Items: []ImportItem{{Kind: declarative.KindAgents, Name: "builder", ID: builder.ID}, {Kind: declarative.KindAgents, Name: "tester", ID: tester.ID}}}
	out := FactoryActivity{TicketsSince: b.started.Add(-30 * 24 * time.Hour)}
	if err := s.addFactoryTickets(ctx, b.tenant, scope, newFactoryPlan(imp), &out); err != nil {
		t.Fatal(err)
	}
	got = nil
	for _, ticket := range out.Tickets {
		got = append(got, string(ticket.Group)+" "+ticket.Step+" "+b.names[ticket.Run.ID])
	}
	if want := []string{"waiting builder old and open", "resting builder build", "resting builder older"}; !slices.Equal(got, want) {
		t.Errorf("tickets = %q, want %q", got, want)
	}
	if first := out.Tickets[1]; !first.OthersHidden || first.Runs != 1 || len(first.Objects) != 1 {
		t.Errorf("ticket = %+v, want the check hidden and the other agent left out", first)
	}

	// A thread links runs too, and is a ticket of a factory. The page of tickets has none for it.
	thread := linkSource(RunSourceThread, "slack:T/C/2", true)
	b.run("asked", builder.ID, RunStateCompleted, 400, "d6", thread)
	b.run("again", builder.ID, RunStateCompleted, 401, "d7", thread)
	threads, err := b.r.ticketPage(ctx, b.tenant, scope, ticketFilter{AnyChain: true}, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := b.r.ticketPage(ctx, b.tenant, scope, ticketFilter{}, nil, 50)
	if err != nil || len(threads) != len(issues)+1 {
		t.Errorf("tickets with threads = %d, without = %d, %v, want one more", len(threads), len(issues), err)
	}
}
