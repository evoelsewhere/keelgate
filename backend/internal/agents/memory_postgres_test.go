package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// memoryBoard is a tenant with an agent whose notes are written through real SQL.
type memoryBoard struct {
	t      *testing.T
	r      *PostgresRepository
	tenant string
	agent  AgentType
}

func newMemoryBoard(t *testing.T) *memoryBoard {
	r, tenant := testRunRepo(t)
	t.Cleanup(func() { _, _ = r.pool.Exec(context.Background(), `DELETE FROM memories WHERE tenant_id=$1`, tenant) })
	return &memoryBoard{t: t, r: r, tenant: tenant, agent: seedRunAgentType(t, r, tenant, IdentityModeAutonomous)}
}

func (b *memoryBoard) memory(o MemoryOwner, state MemoryState, text, runID string) Memory {
	m := Memory{ID: newMemoryID(), TenantID: b.tenant, MemoryOwner: o, MemoryBody: MemoryBody{Text: text, Sources: []string{"a.go:1"}},
		State: state, Trust: TrustPerson, RunID: runID, Author: "user-1", ExpiresAt: time.Now().AddDate(0, 0, 90)}
	if runID != "" {
		m.Trust = TrustAgent
	}
	return m
}

func (b *memoryBoard) add(m Memory) *Memory {
	b.t.Helper()
	saved, created, err := b.r.CreateMemory(context.Background(), m)
	if err != nil || !created {
		b.t.Fatalf("CreateMemory: created %t, %v", created, err)
	}
	return saved
}

func (b *memoryBoard) run() string {
	b.t.Helper()
	id := uuid.NewString()
	if _, _, err := b.r.CreateRun(context.Background(), Run{ID: id, TenantID: b.tenant, AgentTypeID: b.agent.ID}); err != nil {
		b.t.Fatal(err)
	}
	return id
}

func TestPostgres_MemoryLife(t *testing.T) {
	b, ctx := newMemoryBoard(t), context.Background()
	own := MemoryOwner{AgentTypeID: b.agent.ID}
	runID := b.run()
	m := b.add(b.memory(own, MemoryProposed, "The skills tests need -p 1.", runID))

	usable := func() []string {
		t.Helper()
		got, err := b.r.UsableMemories(ctx, b.tenant, b.agent.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		return ids(got)
	}
	if got := usable(); len(got) != 0 {
		t.Fatalf("a proposal reaches runs: %v", got)
	}
	accept := func(m *Memory) error { m.State, m.Text = MemoryActive, "Run the skills tests with -p 1."; return nil }
	if _, err := b.r.ChangeMemory(ctx, b.tenant, m.ID, 7, "user-2", accept); !errors.Is(err, ErrMemoryChanged) {
		t.Errorf("a change of a version nobody read: %v", err)
	}
	if _, err := b.r.ChangeMemory(ctx, "another-tenant", m.ID, 1, "user-2", accept); !errors.Is(err, ErrNotFound) {
		t.Errorf("a change from another tenant: %v", err)
	}
	accepted, err := b.r.ChangeMemory(ctx, b.tenant, m.ID, 1, "user-2", accept)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Version != 2 || accepted.Author != "user-2" || accepted.DecidedBy != "user-2" || accepted.DecidedAt == nil || accepted.RunID != runID {
		t.Errorf("accepted %+v", accepted)
	}
	if got := usable(); !slices.Equal(got, []string{m.ID}) {
		t.Fatalf("usable %v, want the accepted one", got)
	}

	// The run keeps the version it got, and what it says counts for that version alone.
	reader := b.run()
	if err = b.r.GiveMemories(ctx, reader, givenAtStart, []Memory{*accepted}); err != nil {
		t.Fatal(err)
	}
	if err = b.r.GiveMemories(ctx, reader, givenByRecall, []Memory{*accepted}); err != nil {
		t.Fatal(err)
	}
	if err = b.r.PutFeedback(ctx, reader, m.ID, FeedbackWrong, "The flag is gone.", true); err != nil {
		t.Fatal(err)
	}
	if err = b.r.PutFeedback(ctx, b.run(), m.ID, FeedbackWrong, "x", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("feedback on a note the run did not get: %v", err)
	}
	seen, _ := b.r.Memory(ctx, b.tenant, m.ID)
	if seen.Runs != 1 || seen.Wrong != 1 || !seen.wrongOutside || !slices.Equal(seen.Wrongs, []string{"The flag is gone."}) {
		t.Errorf("counts %d runs, %d wrong, %v", seen.Runs, seen.Wrong, seen.Wrongs)
	}
	edited, err := b.r.ChangeMemory(ctx, b.tenant, m.ID, 2, "user-2", func(m *Memory) error { m.Text = "Run them one at a time."; return nil })
	if err != nil || edited.Version != 3 || edited.Wrong != 0 || edited.Runs != 1 {
		t.Errorf("after an edit %+v, %v", edited, err)
	}
	given, err := b.r.GivenMemories(ctx, reader)
	if err != nil || len(given) != 1 {
		t.Fatalf("given %+v, %v", given, err)
	}
	if g := given[0]; g.Text != "Run the skills tests with -p 1." || g.Given != givenAtStart || !g.ChangedSince || g.Feedback != FeedbackWrong {
		t.Errorf("the run shows %+v", g)
	}

	// A note past its end reaches no run, whether or not anything tidied it.
	if _, err = b.r.pool.Exec(ctx, `UPDATE memories SET expires_at = now() - interval '1 minute' WHERE id = $1`, m.ID); err != nil {
		t.Fatal(err)
	}
	if got := usable(); len(got) != 0 {
		t.Errorf("an expired note reaches runs: %v", got)
	}
}

func TestPostgres_MemoryLimits(t *testing.T) {
	b, ctx := newMemoryBoard(t), context.Background()
	own := MemoryOwner{AgentTypeID: b.agent.ID}
	runID := b.run()
	first := b.add(b.memory(own, MemoryProposed, "Lint first.", runID))
	if _, _, err := b.r.CreateMemory(ctx, b.memory(own, MemoryProposed, "Another.", runID)); !errors.Is(err, errRunProposed) {
		t.Errorf("a second proposal of one run: %v", err)
	}
	same, created, err := b.r.CreateMemory(ctx, b.memory(own, MemoryProposed, " lint  FIRST", b.run()))
	if err != nil || created || same.ID != first.ID {
		t.Errorf("the same words from another run: created %t, %v", created, err)
	}
	// The same words may stand for a repository, which is another owner.
	b.add(b.memory(ofShop, MemoryActive, "Lint first.", ""))

	// Writers at once cannot pass the limit.
	var wg sync.WaitGroup
	results := make([]error, maxActiveMemories+8)
	for i := range results {
		wg.Go(func() {
			_, _, results[i] = b.r.CreateMemory(ctx, b.memory(own, MemoryActive, fmt.Sprintf("Note %d", i), ""))
		})
	}
	wg.Wait()
	full := 0
	for _, err := range results {
		if errors.Is(err, ErrMemoryLimit) {
			full++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if full != 8 {
		t.Errorf("%d refused, want 8", full)
	}
	if _, err = b.r.ChangeMemory(ctx, b.tenant, first.ID, 1, "user-1", func(m *Memory) error { m.State = MemoryActive; return nil }); !errors.Is(err, ErrMemoryLimit) {
		t.Errorf("accepting one more: %v", err)
	}
}

func TestPostgres_MemoryRepositories(t *testing.T) {
	b, ctx := newMemoryBoard(t), context.Background()
	b.add(b.memory(ofShop, MemoryActive, "One.", ""))
	b.add(b.memory(ofShop, MemoryProposed, "Two.", b.run()))
	old := b.add(b.memory(MemoryOwner{Repository: "github.com/acme/api"}, MemoryProposed, "Three.", b.run()))
	b.age(old.ID, 31)
	got, err := b.r.MemoryRepositories(ctx, b.tenant)
	if want := []MemoryRepository{{"github.com/acme/api", 0, 0}, {"github.com/acme/shop", 1, 1}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
	if notes, _ := b.r.OwnerMemories(ctx, b.tenant, old.owner()); len(notes) != 0 {
		t.Errorf("a proposal nobody read in a month takes room: %v", ids(notes))
	}
	usable, err := b.r.UsableMemories(ctx, b.tenant, b.agent.ID, []string{ofShop.Repository})
	if err != nil || len(usable) != 1 || !strings.HasPrefix(usable[0].ID, "mem-") {
		t.Errorf("usable %v, %v", ids(usable), err)
	}
}

// age makes a note as old as days.
func (b *memoryBoard) age(id string, days int) {
	b.t.Helper()
	if _, err := b.r.pool.Exec(context.Background(), `UPDATE memories SET created_at = now() - make_interval(days => $2) WHERE id = $1`, id, days); err != nil {
		b.t.Fatal(err)
	}
}

func (b *memoryBoard) waiting(tenant string, granted ...string) string {
	b.t.Helper()
	svc, _ := waitingService(b.r, granted...)
	got, err := svc.Waiting(withPrincipalCtx(context.Background(), tenant, token.PrincipalTypeHuman, "user-1"))
	if err != nil {
		b.t.Fatal(err)
	}
	return saidOf(got)
}

// A caller learns of the proposals of those agents that they may read, in their own tenant, and of no others.
func TestPostgres_WaitingProposals(t *testing.T) {
	b, ctx := newMemoryBoard(t), context.Background()
	other, gone, trial := seedRunAgentType(t, b.r, b.tenant, IdentityModeDelegated), seedRunAgentType(t, b.r, b.tenant, IdentityModeAutonomous), seedRunAgentType(t, b.r, b.tenant, IdentityModeAutonomous)
	own := MemoryOwner{AgentTypeID: b.agent.ID}
	first := b.add(b.memory(own, MemoryProposed, "One.", b.run()))
	b.add(b.memory(own, MemoryProposed, "Two.", b.run()))
	b.add(b.memory(own, MemoryActive, "In use.", ""))
	b.age(b.add(b.memory(own, MemoryProposed, "Too old.", b.run())).ID, 31)
	b.age(first.ID, 9)
	b.age(b.add(b.memory(ofShop, MemoryProposed, "Three.", b.run())).ID, 12)
	b.add(b.memory(MemoryOwner{AgentTypeID: other.ID}, MemoryProposed, "Four.", b.run()))
	b.add(b.memory(MemoryOwner{AgentTypeID: gone.ID}, MemoryProposed, "Of a deleted agent.", b.run()))
	b.add(b.memory(MemoryOwner{AgentTypeID: trial.ID}, MemoryProposed, "Of a comparison.", b.run()))
	for _, change := range []struct{ sql, id string }{
		{`UPDATE agent_types SET deleted_at = now() WHERE id = $1`, gone.ID}, {`UPDATE agent_types SET trial_of = 'x' WHERE id = $1`, trial.ID},
	} {
		if _, err := b.r.pool.Exec(ctx, change.sql, change.id); err != nil {
			t.Fatal(err)
		}
	}

	shop, mine, theirs := "github.com/acme/shop 1 ", b.agent.Slug+" 2 ", other.Slug+" 1 "
	for name, tc := range map[string]struct {
		tenant  string
		granted []string
		want    string
	}{
		"everything":          {b.tenant, []string{"agents:read", "agents:write"}, shop + "true, " + mine + "true, " + theirs + "true; 3 owners, 4 to decide"},
		"the other agent":     {b.tenant, []string{"agents:types:" + other.Slug + ":read"}, theirs + "false; 1 owners, 0 to decide"},
		"repositories":        {b.tenant, []string{"agents:memories:read"}, shop + "false; 1 owners, 0 to decide"},
		"nothing":             {b.tenant, nil, "; 0 owners, 0 to decide"},
		"all, another tenant": {"other-" + b.tenant, []string{"agents:read", "agents:write"}, "; 0 owners, 0 to decide"},
	} {
		if got := b.waiting(tc.tenant, tc.granted...); got != tc.want {
			t.Errorf("%s: got  %s\nwant %s", name, got, tc.want)
		}
	}

	// It holds what the list of the owner holds, and says since when.
	owners, _, err := b.r.WaitingProposals(ctx, b.tenant)
	if err != nil || len(owners) != 5 {
		t.Fatalf("%+v, %v", owners, err)
	}
	if days := time.Since(owners[1].OldestAt).Hours() / 24; owners[1].AgentTypeID != b.agent.ID || days < 8.9 || days > 9.1 {
		t.Errorf("the oldest of %+v is %.1f days old, want 9", owners[1], days)
	}
}

// After 30 days a proposal is still there to read and to reject. It is in nobody's way, and nobody accepts it.
func TestPostgres_UndecidedProposal(t *testing.T) {
	b, ctx := newMemoryBoard(t), context.Background()
	own := MemoryOwner{AgentTypeID: b.agent.ID}
	runID := b.run()
	old := b.add(b.memory(own, MemoryProposed, "The tests need -p 1.", runID))
	if old.Undecided || old.WaitsUntil == nil || old.WaitsUntil.Sub(old.CreatedAt) != proposalWaits {
		t.Errorf("a new one waits until %v, undecided %t", old.WaitsUntil, old.Undecided)
	}
	b.age(old.ID, 31)

	if err := b.decide(old.ID, "accept"); !errors.Is(err, ErrMemoryUndecided) {
		t.Errorf("accepted after 31 days: %v", err)
	}
	if proposal, err := b.r.ProposalOf(ctx, runID); err != nil || !proposal.Undecided {
		t.Errorf("the page of the run: %+v, %v", proposal, err)
	}
	// The words can be proposed again, and all the places for proposals are free.
	for i := range maxWaitingMemories {
		b.add(b.memory(own, MemoryProposed, []string{"The tests need -p 1.", fmt.Sprintf("Note %d.", i)}[min(i, 1)], b.run()))
	}
	listed, err := b.r.ListedMemories(ctx, b.tenant, own)
	if err != nil || len(listed) != maxWaitingMemories+1 {
		t.Fatalf("%d listed, %v", len(listed), err)
	}
	for i, m := range listed {
		if m.Undecided != (i == maxWaitingMemories) || m.Undecided != (m.ID == old.ID) {
			t.Errorf("place %d holds %q, undecided %t", i, m.Text, m.Undecided)
		}
	}
	if elsewhere, err := b.r.ListedMemories(ctx, "other-"+b.tenant, own); err != nil || len(elsewhere) != 0 {
		t.Errorf("another tenant lists %v, %v", ids(elsewhere), err)
	}
	if got := b.inUse(); len(got) != 0 {
		t.Errorf("a run starts with %v", got)
	}
	if err = b.decide(old.ID, "reject"); err != nil {
		t.Errorf("reject: %v", err)
	}
	if now, _ := b.r.Memory(ctx, b.tenant, old.ID); now.State != MemoryRejected || now.Undecided || now.WaitsUntil != nil {
		t.Errorf("after the rejection %+v", now)
	}
}

func TestPostgres_CauseBefore(t *testing.T) {
	b, ctx := newMemoryBoard(t), context.Background()
	chain, start := uuid.NewString(), time.Now().UTC().Add(-time.Hour)
	if _, err := b.r.pool.Exec(ctx, `INSERT INTO run_link_chains (id, tenant_id) VALUES ($1, $2)`, chain, b.tenant); err != nil {
		t.Fatal(err)
	}
	add := func(minute int, set string) string {
		t.Helper()
		id := b.run()
		if _, err := b.r.pool.Exec(ctx, `UPDATE runs SET link_chain_id = $2, created_at = $3, `+set+` WHERE id = $1`, id, chain, start.Add(time.Duration(minute)*time.Minute)); err != nil {
			t.Fatal(err)
		}
		return id
	}
	person := add(0, `created_by = 'user-1'`)
	add(1, `trigger_id = 'e', trigger_kind = 'event', delivery_id = 'd1'`)
	last := add(2, `trigger_id = 'e', trigger_kind = 'event', delivery_id = 'd2'`)
	run, err := b.r.GetRun(ctx, last)
	if err != nil {
		t.Fatal(err)
	}
	cause, found, err := b.r.CauseBefore(ctx, *run)
	if err != nil || !found || cause.ID != person {
		t.Errorf("cause %s, %t, %v, want the person's run %s", cause.ID, found, err, person)
	}
}

// A person who said no is not asked again about the same words, for a while. What the person writes is not held to it.
func TestPostgres_DeclinedWords(t *testing.T) {
	for name, tc := range map[string]struct {
		state    MemoryState
		decision string
	}{"rejected": {MemoryProposed, "reject"}, "retired": {MemoryActive, "retire"}} {
		t.Run(name, func(t *testing.T) {
			b, ctx := newMemoryBoard(t), context.Background()
			own := MemoryOwner{AgentTypeID: b.agent.ID}
			m := b.add(b.memory(own, tc.state, "The tests need -p 1.", b.run()))
			if _, err := b.r.ChangeMemory(ctx, b.tenant, m.ID, 1, "user-2", func(m *Memory) error { return MemoryChange{Decision: tc.decision}.apply(m, time.Now()) }); err != nil {
				t.Fatal(err)
			}
			again := func() error {
				_, _, err := b.r.CreateMemory(ctx, b.memory(own, MemoryProposed, "the tests need  -p 1", b.run()))
				return err
			}
			if err := again(); !errors.Is(err, ErrMemoryDeclined) {
				t.Errorf("a run proposed it again: %v", err)
			}
			b.add(b.memory(own, MemoryProposed, "The tests need Docker.", b.run()))
			if _, err := b.r.pool.Exec(ctx, `UPDATE memories SET decided_at = now() - interval '91 days' WHERE id = $1`, m.ID); err != nil {
				t.Fatal(err)
			}
			if err := again(); err != nil {
				t.Errorf("three months later: %v", err)
			}
		})
	}
	b := newMemoryBoard(t)
	own := MemoryOwner{AgentTypeID: b.agent.ID}
	m := b.add(b.memory(own, MemoryProposed, "The tests need -p 1.", b.run()))
	if _, err := b.r.ChangeMemory(context.Background(), b.tenant, m.ID, 1, "user-2", func(m *Memory) error { m.State = MemoryRejected; return nil }); err != nil {
		t.Fatal(err)
	}
	b.add(b.memory(own, MemoryActive, "The tests need -p 1.", ""))
	// The words are in use now, so a run hears that they are known.
	if same, created, err := b.r.CreateMemory(context.Background(), b.memory(own, MemoryProposed, "The tests need -p 1.", b.run())); err != nil || created || same.State != MemoryActive {
		t.Errorf("a proposal of what is in use: created %t, %+v, %v", created, same, err)
	}
}

// joined adds two notes in use and a proposal of the tidying in place of both.
func (b *memoryBoard) joined(o MemoryOwner) (one, two, proposal *Memory) {
	b.t.Helper()
	one, two = b.add(b.memory(o, MemoryActive, "Port is 80.", "")), b.add(b.memory(o, MemoryActive, "Use TLS.", ""))
	p := b.memory(o, MemoryProposed, "Port is 80, use TLS.", "")
	p.Trust, p.DreamID, p.Author = TrustAgent, "dream-1", dreamAuthor
	p.Replaces, p.replacesVersions = []string{one.ID, two.ID}, map[string]int{one.ID: 1, two.ID: 1}
	return one, two, b.add(p)
}

func (b *memoryBoard) decide(id, decision string) error {
	_, err := b.r.ChangeMemory(context.Background(), b.tenant, id, 1, "user-1", func(m *Memory) error {
		return MemoryChange{Decision: decision}.apply(m, time.Now())
	})
	return err
}

func (b *memoryBoard) inUse() []string {
	b.t.Helper()
	notes, err := b.r.UsableMemories(context.Background(), b.tenant, b.agent.ID, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	return ids(notes)
}

// A joined note holds the words of the notes it was written from. One that a person retired since must not come back with it.
func TestPostgres_JoinedNoteOfARetiredOne(t *testing.T) {
	b := newMemoryBoard(t)
	one, two, joined := b.joined(MemoryOwner{AgentTypeID: b.agent.ID})
	if err := b.decide(one.ID, "retire"); err != nil {
		t.Fatal(err)
	}
	if err := b.decide(joined.ID, "accept"); !errors.Is(err, ErrMemoryOutdated) {
		t.Errorf("accepted over a retired note: %v", err)
	}
	if got := b.inUse(); !slices.Equal(got, []string{two.ID}) {
		t.Errorf("in use: %v, want the other one alone", got)
	}
	// Whoever brings the note back means it again.
	if err := b.decide(one.ID, "restore"); err != nil {
		t.Fatal(err)
	}
	if err := b.decide(joined.ID, "accept"); err != nil {
		t.Errorf("after the restore: %v", err)
	}
}

// A rejected proposal that is restored comes into use for the first time, as an accepted one does.
func TestPostgres_RestoreOfARejectedJoinedNote(t *testing.T) {
	b := newMemoryBoard(t)
	one, _, joined := b.joined(MemoryOwner{AgentTypeID: b.agent.ID})
	for _, decision := range []string{"reject", "restore"} {
		if err := b.decide(joined.ID, decision); err != nil {
			t.Fatal(err)
		}
	}
	if got := b.inUse(); !slices.Equal(got, []string{joined.ID}) {
		t.Fatalf("in use: %v, want the joined one alone", got)
	}
	// It has done that. A person who brings one of the old ones back, and later the joined one, keeps both.
	for _, step := range [][2]string{{one.ID, "restore"}, {joined.ID, "retire"}, {joined.ID, "restore"}} {
		if err := b.decide(step[0], step[1]); err != nil {
			t.Fatal(step, err)
		}
	}
	if got := b.inUse(); len(got) != 2 || !slices.Contains(got, one.ID) || !slices.Contains(got, joined.ID) {
		t.Errorf("in use: %v, want both", got)
	}
}

// What a run says about a note counts for the version that it read last, whatever became of the note since.
func TestPostgres_FeedbackOnTheVersionReadLast(t *testing.T) {
	b, ctx := newMemoryBoard(t), context.Background()
	m := b.add(b.memory(MemoryOwner{AgentTypeID: b.agent.ID}, MemoryActive, "Use --old.", ""))
	run, other := b.run(), b.run()
	give := func(run, given string, m *Memory) {
		t.Helper()
		if err := b.r.GiveMemories(ctx, run, given, []Memory{*m}); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(version int, text string) *Memory {
		t.Helper()
		m, err := b.r.ChangeMemory(ctx, b.tenant, m.ID, version, "user-2", func(m *Memory) error { m.Text = text; return nil })
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	give(run, givenAtStart, m)
	give(other, givenAtStart, m)
	second := edit(1, "Use --new.")
	give(run, givenByRecall, second)
	give(run, givenByRecall, second)
	say := func(run string) *Memory {
		t.Helper()
		if err := b.r.PutFeedback(ctx, run, m.ID, FeedbackWrong, "There is no --new.", false); err != nil {
			t.Fatal(err)
		}
		now, err := b.r.Memory(ctx, b.tenant, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		return now
	}
	// The other run read the first version alone, so what it says is not about the second.
	if now := say(other); now.Wrong != 0 || now.Runs != 2 {
		t.Errorf("a report on the first version counts for the second: %d wrong, %d runs", now.Wrong, now.Runs)
	}
	if now := say(run); now.Wrong != 1 || now.Runs != 2 {
		t.Errorf("%d wrong and %d runs, want 1 and 2", now.Wrong, now.Runs)
	}
	given, err := b.r.GivenMemories(ctx, run)
	if err != nil || len(given) != 2 {
		t.Fatalf("given %+v, %v", given, err)
	}
	if g := given[0]; g.Given != givenAtStart || g.Text != "Use --old." || g.Feedback != "" {
		t.Errorf("it started with %+v", g)
	}
	if g := given[1]; g.Given != givenByRecall || g.Text != "Use --new." || g.Feedback != FeedbackWrong {
		t.Errorf("it found %+v", g)
	}
	// A third version that the run never read takes no report on the second.
	edit(2, "Use --newest.")
	if now := say(run); now.Version != 3 || now.Wrong != 0 {
		t.Errorf("version %d has %d reports of a run that did not read it", now.Version, now.Wrong)
	}
}

// byRun is a note that a run wrote and nobody approved.
func (b *memoryBoard) byRun(o MemoryOwner, text string) Memory {
	m := b.memory(o, MemoryActive, text, b.run())
	m.Author = token.AgentPrincipalID(b.tenant, b.agent.Slug)
	return m
}

func (b *memoryBoard) state(id string) (MemoryState, string) {
	b.t.Helper()
	m, err := b.r.Memory(context.Background(), b.tenant, id)
	if err != nil {
		b.t.Fatal(err)
	}
	return m.State, m.DecidedBy
}

// Nobody approves the notes of runs, so the places in use turn over by themselves, and what a person vouched for stays.
func TestPostgres_NotesOfRunsMakeRoom(t *testing.T) {
	b, ctx := newMemoryBoard(t), context.Background()
	own := MemoryOwner{AgentTypeID: b.agent.ID}
	person := b.add(b.memory(own, MemoryActive, "Written by a person.", ""))
	first := b.add(b.byRun(own, "The first of a run."))
	confirmed := b.add(b.byRun(own, "The second of a run, which a person confirms."))
	if _, err := b.r.ChangeMemory(ctx, b.tenant, confirmed.ID, 1, "user-2", func(m *Memory) error {
		m.ExpiresAt = m.ExpiresAt.AddDate(0, 0, 9)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for i := range maxActiveMemories - 3 {
		b.add(b.byRun(own, fmt.Sprintf("Note %d of a run.", i)))
	}
	if state, _ := b.state(first.ID); state != MemoryActive {
		t.Fatalf("a note left before the places were taken: %s", state)
	}
	newest := b.add(b.byRun(own, "One more."))
	if state, by := b.state(first.ID); state != MemoryRetired || by != retiredForRoom {
		t.Errorf("the oldest note of a run is %s by %q", state, by)
	}
	for _, id := range []string{person.ID, confirmed.ID, newest.ID} {
		if state, _ := b.state(id); state != MemoryActive {
			t.Errorf("%s is %s", id, state)
		}
	}
	// It made room and was not wrong, so a run may write it again. A person still meets the limit.
	b.add(b.byRun(own, "The first of a run."))
	if _, _, err := b.r.CreateMemory(ctx, b.memory(own, MemoryActive, "A person's, too many.", "")); !errors.Is(err, ErrMemoryLimit) {
		t.Errorf("a person's note beside %d others: %v", maxActiveMemories, err)
	}
}

func TestPostgres_RunsTakeAWrongNoteOut(t *testing.T) {
	b, ctx := newMemoryBoard(t), context.Background()
	own := MemoryOwner{AgentTypeID: b.agent.ID}
	say := func(id string, f MemoryFeedback, outside bool) {
		t.Helper()
		m, err := b.r.Memory(ctx, b.tenant, id)
		if err != nil {
			t.Fatal(err)
		}
		run := b.run()
		if err = b.r.GiveMemories(ctx, run, givenAtStart, []Memory{*m}); err != nil {
			t.Fatal(err)
		}
		if err = b.r.PutFeedback(ctx, run, id, f, "why", outside); err != nil {
			t.Fatal(err)
		}
	}
	m := b.add(b.byRun(own, "The flag is -x."))
	say(m.ID, FeedbackHelped, false)
	say(m.ID, FeedbackWrong, true)
	say(m.ID, FeedbackWrong, true)
	say(m.ID, FeedbackWrong, false)
	if state, _ := b.state(m.ID); state != MemoryActive {
		t.Fatalf("as many known runs called it helpful as wrong, and it is %s", state)
	}
	say(m.ID, FeedbackWrong, false)
	if state, by := b.state(m.ID); state != MemoryRetired || by != retiredWrong {
		t.Errorf("a wrong note is %s by %q", state, by)
	}
	if _, _, err := b.r.CreateMemory(ctx, b.byRun(own, "the flag is -x")); !errors.Is(err, ErrMemoryDeclined) {
		t.Errorf("the same words again: %v", err)
	}
	// What a person wrote is for a person to take out.
	person := b.add(b.memory(own, MemoryActive, "Written by a person.", ""))
	say(person.ID, FeedbackWrong, false)
	if state, _ := b.state(person.ID); state != MemoryActive {
		t.Errorf("a run took out a person's note: %s", state)
	}
}

func TestPostgres_OutsiderJoined(t *testing.T) {
	b, ctx := newMemoryBoard(t), context.Background()
	var chain string
	newChain := func() {
		t.Helper()
		chain = uuid.NewString()
		if _, err := b.r.pool.Exec(ctx, `INSERT INTO run_link_chains (id, tenant_id) VALUES ($1, $2)`, chain, b.tenant); err != nil {
			t.Fatal(err)
		}
	}
	run := func(linked bool) Run {
		t.Helper()
		id := b.run()
		if linked {
			if _, err := b.r.pool.Exec(ctx, `UPDATE runs SET link_chain_id = $2 WHERE id = $1`, id, chain); err != nil {
				t.Fatal(err)
			}
		}
		got, err := b.r.GetRun(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return *got
	}
	for name, tc := range map[string]struct {
		event, payload string
		want           bool
	}{
		"nobody":                     {"", "", false},
		"a person in the console":    {eventHumanMessage, `{"content":"x","sender":{"type":"HUMAN"}}`, false},
		"an agent":                   {eventHumanMessage, `{"content":"x","sender":{"type":"AGENT"}}`, true},
		"a stranger's comment":       {eventTriggerMessage, `{"sender":{"name":"mallory","match":"none","provider":"github"}}`, true},
		"no sender":                  {eventTriggerMessage, `{"content":"x"}`, true},
		"a member's comment":         {eventTriggerMessage, `{"sender":{"name":"ann","match":"link","provider":"github"}}`, false},
		"somebody the trigger lists": {eventTriggerMessage, `{"sender":{"name":"bo","match":"none","listed":true,"provider":"github"}}`, false},
		"the App of the agents":      {eventTriggerMessage, `{"sender":{"name":"keelgate[bot]","match":"none","provider":"github"}}`, false},
		"a name that looks like it":  {eventTriggerMessage, `{"sender":{"name":"keelgate[bot]","match":"none","provider":"slack"}}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			newChain()
			before, between, last, other := run(true), run(true), run(true), run(false)
			for i, in := range []Run{before, between, last} {
				if _, err := b.r.pool.Exec(ctx, `DELETE FROM run_events WHERE run_id = ANY($1)`, []string{before.ID, between.ID, last.ID}); err != nil {
					t.Fatal(err)
				}
				if tc.event != "" {
					if _, err := b.r.pool.Exec(ctx, `INSERT INTO run_events (run_id, event_type, payload) VALUES ($1, $2, $3)`, in.ID, tc.event, tc.payload); err != nil {
						t.Fatal(err)
					}
				}
				if got, err := b.r.OutsiderJoined(ctx, before, last); err != nil || got != tc.want {
					t.Errorf("in run %d of the chain: %t, %v, want %t", i+1, got, err, tc.want)
				}
			}
			if got, err := b.r.OutsiderJoined(ctx, other, other); err != nil || got {
				t.Errorf("a run beside the chain: %t, %v", got, err)
			}
		})
	}
	// What was said in a run whose messages were deleted is not known.
	gone := run(false)
	if _, err := b.r.pool.Exec(ctx, `UPDATE runs SET record_deleted_at = now(), record_kept_days = 30 WHERE id = $1`, gone.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := b.r.OutsiderJoined(ctx, gone, gone); err != nil || !got {
		t.Errorf("a run without its messages: %t, %v", got, err)
	}
}
