package agents

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

// fakeStages is a tenant's prefix of stage labels.
type fakeStages struct {
	prefix string
	err    error
}

func (f fakeStages) StageLabelPrefix(context.Context, string) (string, bool, error) {
	return f.prefix, false, f.err
}

// ticketBoard makes runs in chosen states at chosen minutes and reads the page as one caller.
type ticketBoard struct {
	t       *testing.T
	r       *PostgresRepository
	tenant  string
	started time.Time
	names   map[string]string // by run id
}

func newTicketBoard(t *testing.T) *ticketBoard {
	r, tenant := testRunRepo(t)
	t.Cleanup(func() {
		_, _ = r.pool.Exec(context.Background(), `DELETE FROM trigger_tickets WHERE tenant_id=$1`, tenant)
	})
	return &ticketBoard{t: t, r: r, tenant: tenant, started: time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second), names: map[string]string{}}
}

func (b *ticketBoard) run(name, agentID string, state RunState, minute int, delivery string, sources ...RunSource) string {
	b.t.Helper()
	run := startLinked(b.t, b.r, b.tenant, agentID, sources...)
	at := b.started.Add(time.Duration(minute) * time.Minute)
	if _, err := b.r.pool.Exec(context.Background(), `
		UPDATE runs SET state = $2, created_at = $3::timestamptz, started_at = $3::timestamptz, updated_at = $3::timestamptz, delivery_id = NULLIF($4, ''),
		       completed_at = CASE WHEN $5 THEN $3::timestamptz END, trigger_id = $1
		WHERE  id = $1`, run.ID, string(state), at, delivery, state.Terminal()); err != nil {
		b.t.Fatalf("set the state of %s: %v", name, err)
	}
	b.names[run.ID] = name
	return run.ID
}

func (b *ticketBoard) page(scope RunScope, prefix string, after *ticketPlace, limit int) TicketPage {
	b.t.Helper()
	s := &RunService{repo: b.r}
	s.SetTickets(b.r, fakeStages{prefix: prefix})
	page, err := s.readTickets(context.Background(), b.tenant, scope, after, limit)
	if err != nil {
		b.t.Fatalf("readTickets: %v", err)
	}
	return page
}

// lines is each ticket as "group run", in order.
func (b *ticketBoard) lines(p TicketPage) []string {
	out := []string{}
	for _, t := range p.Tickets {
		out = append(out, fmt.Sprintf("%s %s", t.Group, b.names[t.Run.ID]))
	}
	return out
}

func issueSource(n int) RunSource {
	return linkSource(RunSourceIssue, fmt.Sprintf("github:github.com/acme/api#%d", n), true)
}

func pullSource(n int) RunSource {
	return linkSource(RunSourcePullRequest, fmt.Sprintf("github:github.com/acme/api#%d", n), true)
}

// The order of the page, what makes a ticket wait, and what is no ticket.
func TestPostgres_TicketsOrder(t *testing.T) {
	b := newTicketBoard(t)
	at := seedRunAgentType(t, b.r, b.tenant, IdentityModeAutonomous)
	_, other := testRunRepo(t)
	otherAt := seedRunAgentType(t, b.r, other, IdentityModeAutonomous)
	startLinked(t, b.r, other, otherAt.ID, issueSource(1))

	b.run("done", at.ID, RunStateCompleted, 100, "d1", issueSource(1))
	b.run("failed", at.ID, RunStateFailed, 110, "d2", issueSource(2))
	b.run("asks", at.ID, RunStateIdle, 10, "d3", issueSource(3))
	b.run("asks later", at.ID, RunStateIdle, 20, "d4", issueSource(4))
	b.run("works", at.ID, RunStateActive, 30, "d5", issueSource(5))
	b.run("queued", at.ID, RunStatePending, 40, "d6", issueSource(6))
	// A later event started another run, so nobody waits for an answer to the first.
	b.run("answered elsewhere", at.ID, RunStateIdle, 5, "d7", issueSource(7))
	b.run("went on", at.ID, RunStateActive, 50, "d8", issueSource(7))
	// Two agents of one event work side by side: one asks while the other works.
	b.run("asks beside", at.ID, RunStateIdle, 60, "d9", issueSource(8))
	b.run("works beside", at.ID, RunStateActive, 61, "d9", issueSource(8))
	// A run still at work counts although a later one ended.
	b.run("long", at.ID, RunStateActive, 1, "d10", issueSource(9))
	b.run("short", at.ID, RunStateCompleted, 25, "d11", issueSource(9))
	// Two runs that no trigger started have no event in common.
	b.run("by hand", at.ID, RunStateIdle, 2, "", issueSource(10))
	b.run("by hand again", at.ID, RunStateCompleted, 3, "", issueSource(10))
	b.run("chat", at.ID, RunStateIdle, 70, "", linkSource(RunSourceThread, "slack:T/C/1", true))
	b.run("no object", at.ID, RunStateIdle, 71, "")
	gone := b.run("terminated", at.ID, RunStateTerminated, 72, "", issueSource(11))
	if _, err := b.r.pool.Exec(context.Background(), `UPDATE runs SET deleted_at = now() WHERE id = $1`, gone); err != nil {
		t.Fatal(err)
	}

	scope := RunScope{AgentTypeIDs: []string{at.ID, otherAt.ID}, Vis: RunVisibility{SeeAll: true}}
	want := []string{
		"waiting asks beside", "waiting asks later", "waiting asks",
		"working went on", "working queued", "working works", "working long",
		"resting failed", "resting done", "resting by hand again",
	}
	if got := b.lines(b.page(scope, "", nil, 50)); !slices.Equal(got, want) {
		t.Errorf("tickets = %q, want %q", got, want)
	}

	// Pages of three join up to the same list, and the last one has no cursor.
	var got []string
	var after *ticketPlace
	for range 5 {
		p := b.page(scope, "", after, 3)
		got = append(got, b.lines(p)...)
		if p.NextCursor == nil {
			break
		}
		var err error
		if after, err = decodeTicketCursor(*p.NextCursor); err != nil {
			t.Fatalf("decode cursor: %v", err)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("tickets page by page = %q, want %q", got, want)
	}
	if p := b.page(scope, "", nil, 10); p.NextCursor != nil {
		t.Error("a page that holds all tickets has a next one")
	}
	if got := b.page(RunScope{Vis: RunVisibility{SeeAll: true}}, "", nil, 50); len(got.Tickets) != 0 {
		t.Errorf("tickets with no agent in scope = %d", len(got.Tickets))
	}
}

// State, cost and runs are those the caller may read, and the others are only said to exist.
func TestPostgres_TicketsHiddenRuns(t *testing.T) {
	b := newTicketBoard(t)
	at := seedRunAgentType(t, b.r, b.tenant, IdentityModeAutonomous)
	secret := seedRunAgentType(t, b.r, b.tenant, IdentityModeAutonomous)
	mine := b.run("mine", at.ID, RunStateCompleted, 1, "d1", issueSource(1))
	hidden := b.run("hidden", secret.ID, RunStateIdle, 2, "d2", issueSource(1))
	b.run("only hidden", secret.ID, RunStateIdle, 3, "d3", issueSource(2))
	open := b.run("open", at.ID, RunStateCompleted, 0, "d4", issueSource(3), pullSource(30))
	spendOf(t, b.r, b.tenant, mine, "success", 1.5)
	spendOf(t, b.r, b.tenant, hidden, "success", 40)
	spendOf(t, b.r, b.tenant, open, "success", 2)

	p := b.page(RunScope{AgentTypeIDs: []string{at.ID}, Vis: RunVisibility{SeeAll: true}}, "", nil, 50)
	if got := b.lines(p); !slices.Equal(got, []string{"resting mine", "resting open"}) {
		t.Fatalf("tickets = %q", got)
	}
	if got := p.Tickets[0]; got.CostUSD != 1.5 || got.Runs != 1 || !got.OthersHidden {
		t.Errorf("ticket with a hidden run = %+v", got)
	}
	if got := p.Tickets[1]; got.CostUSD != 2 || got.OthersHidden || len(got.Objects) != 2 || got.Objects[0].Label != "acme/api#3" ||
		got.Objects[0].URL != "https://example.com/github:github.com/acme/api#3" || got.Objects[0].HeardAt != nil {
		t.Errorf("ticket without a hidden run = %+v", got)
	}
}

// The title and the stage come from what keelgate-triggers keeps, for this tenant alone, and a ticket it knows nothing of
// says so.
func TestPostgres_TicketsStage(t *testing.T) {
	b := newTicketBoard(t)
	ctx := context.Background()
	at := seedRunAgentType(t, b.r, b.tenant, IdentityModeAutonomous)
	b.run("known", at.ID, RunStateCompleted, 3, "d1", issueSource(1), pullSource(10))
	b.run("forgotten", at.ID, RunStateCompleted, 2, "d2", issueSource(2))
	b.run("never heard of", at.ID, RunStateCompleted, 1, "d3", issueSource(3))
	for _, row := range []struct {
		tenant, key, title string
		labels             any
	}{
		{b.tenant, "github:github.com/acme/api#1", "Retry the upload", `[{"name":"bug"},{"name":"stage:build","since":"2026-12-01T10:00:00Z"}]`},
		{b.tenant, "github:github.com/acme/api#10", "Retry", `[{"name":"stage:review","since":"2026-12-02T10:00:00Z"}]`},
		{b.tenant, "github:github.com/acme/api#2", "Quota", nil},
		{b.tenant + "-other", "github:github.com/acme/api#3", "Another tenant's", `[{"name":"stage:qa"}]`},
	} {
		if _, err := b.r.pool.Exec(ctx, `
			INSERT INTO trigger_tickets (tenant_id, object_key, source_id, title, url, labels, changed_at)
			VALUES ($1, $2, 's', $3, 'https://github.com/x', $4::jsonb, now())`, row.tenant, row.key, row.title, row.labels); err != nil {
			t.Fatalf("seed a ticket: %v", err)
		}
	}
	t.Cleanup(func() { _, _ = b.r.pool.Exec(ctx, `DELETE FROM trigger_tickets WHERE tenant_id=$1`, b.tenant+"-other") })

	scope := RunScope{AgentTypeIDs: []string{at.ID}, Vis: RunVisibility{SeeAll: true}}
	p := b.page(scope, "stage:", nil, 50)
	if len(p.Tickets) != 3 {
		t.Fatalf("tickets = %q", b.lines(p))
	}
	known, forgotten, never := p.Tickets[0], p.Tickets[1], p.Tickets[2]
	if known.Title != "Retry the upload" || known.Stage == nil || known.Stage.Name != "review" || known.Stage.Since == nil || known.StageUnknown {
		t.Errorf("known ticket = %+v, stage %+v, want the issue's title and the stage set last", known, known.Stage)
	}
	if s := known.Objects[0].Stage; s == nil || s.Name != "build" {
		t.Errorf("stage of the issue = %+v, want build", s)
	}
	if forgotten.Title != "Quota" || forgotten.Stage != nil || !forgotten.StageUnknown {
		t.Errorf("ticket with forgotten labels = %+v", forgotten)
	}
	if never.Title != "" || never.Stage != nil || !never.StageUnknown {
		t.Errorf("ticket nothing was heard of = %+v", never)
	}
	for _, ticket := range b.page(scope, "", nil, 50).Tickets {
		if ticket.Stage != nil || ticket.StageUnknown {
			t.Errorf("without a prefix the stage = %+v, unknown %v, want neither", ticket.Stage, ticket.StageUnknown)
		}
	}
}
