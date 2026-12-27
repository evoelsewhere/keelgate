package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	inference "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
)

func TestPostgres_Dreams(t *testing.T) {
	b, ctx := newMemoryBoard(t), context.Background()
	t.Cleanup(func() {
		_, _ = b.r.pool.Exec(ctx, `DELETE FROM memory_dreams WHERE tenant_id=$1`, b.tenant)
		_, _ = b.r.pool.Exec(ctx, `DELETE FROM memory_dream_owners WHERE tenant_id=$1`, b.tenant)
		_, _ = b.r.pool.Exec(ctx, `DELETE FROM memory_dream_settings WHERE tenant_id=$1`, b.tenant)
	})
	if s, err := b.r.DreamSettings(ctx, b.tenant); err != nil || s.Enabled || s.LimitUSD != defaultDreamUSD {
		t.Errorf("without settings: %+v, %v", s, err)
	}
	if err := b.r.SetDreamSettings(ctx, b.tenant, DreamSettings{Enabled: true, Model: "m/a", Hour: 18, LimitUSD: 0.5}, "user-1"); err != nil {
		t.Fatal(err)
	}
	scopes, err := b.r.graderModelScopes(ctx, b.tenant)
	if err != nil || !slices.Equal(scopes, []string{"inference:m:a:use"}) {
		t.Errorf("the grant would hold %v, %v", scopes, err)
	}
	due := func(hour int) bool {
		t.Helper()
		got, err := b.r.DueDreams(ctx, time.Date(2026, 12, 26, hour, 5, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		_, ok := got[b.tenant]
		return ok
	}
	for hour, want := range map[int]bool{17: false, 18: true, 23: true, 0: false} {
		if got := due(hour); got != want {
			t.Errorf("due at %d: %t, want %t", hour, got, want)
		}
	}
	own := MemoryOwner{AgentTypeID: b.agent.ID}
	first, second := b.add(b.memory(own, MemoryActive, "Lint first.", "")), b.add(b.memory(own, MemoryActive, "Lint before tests.", ""))
	b.add(b.memory(ofShop, MemoryProposed, "Waits.", b.run()))
	night := Dream{ID: newEvalID("dream"), TenantID: b.tenant, Night: "2026-12-26", Model: "m/a"}
	for i, want := range []bool{true, false} {
		if begun, err := b.r.BeginDream(ctx, night); err != nil || begun != want {
			t.Errorf("BeginDream %d: %t, %v", i, begun, err)
		}
	}
	if due(18) {
		t.Error("a second night of one date")
	}
	owners := func() []MemoryOwner {
		t.Helper()
		got, err := b.r.DreamOwners(ctx, b.tenant, 10)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := owners(); !slices.Equal(got, []MemoryOwner{own}) {
		t.Errorf("it looks at %+v", got)
	}

	// A proposal that stands for two notes retires them when a person accepts it, and no other.
	p := b.memory(own, MemoryProposed, "Lint, then run the tests.", "")
	p.Trust, p.DreamID, p.Replaces, p.Author = TrustAgent, night.ID, []string{first.ID, second.ID}, dreamAuthor
	proposal := b.add(p)
	if stored, err := b.r.AdviseMemory(ctx, b.tenant, first.ID, 1, "It is gone."); err != nil || !stored {
		t.Fatal(stored, err)
	}
	if m, _ := b.r.Memory(ctx, b.tenant, first.ID); m.Advice != "It is gone." || m.State != MemoryActive {
		t.Errorf("advised %+v", m)
	}
	if _, err = b.r.ChangeMemory(ctx, b.tenant, proposal.ID, 1, "user-2", func(m *Memory) error { m.State = MemoryActive; return nil }); err != nil {
		t.Fatal(err)
	}
	usable, _ := b.r.UsableMemories(ctx, b.tenant, b.agent.ID, nil)
	if !slices.Equal(ids(usable), []string{proposal.ID}) {
		t.Errorf("in use after the accept: %v", ids(usable))
	}
	night.State, night.Proposals, night.CostUSD = "done", 1, 0.02
	if err = b.r.EndDream(ctx, night); err != nil {
		t.Fatal(err)
	}
	if got, err := b.r.Dreams(ctx, b.tenant, 5); err != nil || len(got) != 1 || got[0].State != "done" || got[0].CostUSD != 0.02 || got[0].Night != "2026-12-26" {
		t.Errorf("nights %+v, %v", got, err)
	}

	// What was corrected after a proposal was written does not retire with it, and what retires says so in an event.
	late := b.memory(own, MemoryProposed, "Lint, then run all the tests.", "")
	late.Trust, late.DreamID, late.Replaces, late.replacesVersions, late.Author = TrustAgent, night.ID, []string{proposal.ID}, map[string]int{proposal.ID: 1}, dreamAuthor
	waits := b.add(late)
	if _, err = b.r.ChangeMemory(ctx, b.tenant, proposal.ID, 1, "user-2", func(m *Memory) error { m.Text = "Lint, then test."; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err = b.r.ChangeMemory(ctx, b.tenant, waits.ID, 1, "user-2", func(m *Memory) error { m.State = MemoryActive; return nil }); !errors.Is(err, ErrMemoryOutdated) {
		t.Errorf("a proposal from an old text was accepted: %v", err)
	}
	var retired int
	if err = b.r.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM event_outbox WHERE tenant_id = $1 AND type = 'agents.memory.updated.v1' AND envelope #>> '{data,entity,state}' = 'retired'`, b.tenant).Scan(&retired); err != nil || retired != 2 {
		t.Errorf("%d events of retired notes, %v, want 2", retired, err)
	}

	// The errors that several runs ended with, on the night after. A report counts from when it was given.
	if err = b.r.LookedAt(ctx, b.tenant, own, time.Now()); err != nil {
		t.Fatal(err)
	}
	reader := b.run()
	kept, err := b.r.Memory(ctx, b.tenant, proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.r.GiveMemories(ctx, reader, givenAtStart, []Memory{*kept}); err != nil {
		t.Fatal(err)
	}
	if err = b.r.LookedAt(ctx, b.tenant, own, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err = b.r.PutFeedback(ctx, reader, kept.ID, FeedbackWrong, "It is gone.", false); err != nil {
		t.Fatal(err)
	}
	if got := owners(); !slices.Equal(got, []MemoryOwner{own}) {
		t.Errorf("a late report is not seen: %+v", got)
	}
	if err = b.r.LookedAt(ctx, b.tenant, own, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := owners(); len(got) != 0 {
		t.Errorf("nothing is new and it looks at %+v", got)
	}
	for i := range 3 {
		id := b.run()
		if _, err = b.r.AppendRunEvent(ctx, RunEvent{RunID: id, EventType: "run_error", Payload: []byte(`{"code":"x","message":"The prompt is too long."}`), CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if got := owners(); (len(got) == 1) != (i == 2) {
			t.Errorf("after %d runs it looks at %+v", i+1, got)
		}
	}
	repeated, err := b.r.RepeatedErrors(ctx, b.tenant, b.agent.ID, time.Now().Add(-time.Hour), 3)
	if err != nil || len(repeated) != 1 || repeated[0].Runs != 3 || len(repeated[0].RunIDs) != 3 || repeated[0].Message != "The prompt is too long." {
		t.Errorf("repeated %+v, %v", repeated, err)
	}

	// A night whose process is gone ends, and one that may still run does not.
	cut := Dream{ID: newEvalID("dream"), TenantID: b.tenant, Night: "2026-12-27", Model: "m/a"}
	if _, err = b.r.BeginDream(ctx, cut); err != nil {
		t.Fatal(err)
	}
	if err = b.r.FailCutDreams(ctx, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.r.Dreams(ctx, b.tenant, 1); got[0].State != "running" {
		t.Errorf("a night that runs is %s", got[0].State)
	}
	if err = b.r.FailCutDreams(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.r.Dreams(ctx, b.tenant, 1); got[0].State != "failed" || got[0].EndedAt == nil {
		t.Errorf("a night whose process is gone is %+v", got[0])
	}
}

// nightModel answers from the notes that it is shown.
type nightModel func(notes string) (string, error)

func (f nightModel) ChatCompletion(_ context.Context, _ string, r inference.ChatRequest) (inference.ChatResponse, error) {
	answer, err := f(r.Messages[1].Content)
	return inference.ChatResponse{Content: answer, CostUSD: new(0.01)}, err
}

const noChanges = `{"changes":[]}`

// tidyingNights plays nights for one tenant alone, each under a date of its own.
func tidyingNights(t *testing.T) (*memoryBoard, func(nightModel) Dream) {
	b, ctx := newMemoryBoard(t), context.Background()
	t.Cleanup(func() {
		for _, table := range []string{"memory_dreams", "memory_dream_owners"} {
			_, _ = b.r.pool.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id=$1`, b.tenant)
		}
	})
	types, _ := newModeTestService(t)
	date := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	return b, func(m nightModel) Dream {
		t.Helper()
		date = date.AddDate(0, 0, 1)
		n := Dream{ID: newEvalID("dream"), TenantID: b.tenant, Night: date.Format(time.DateOnly), Model: "m/a"}
		if begun, err := b.r.BeginDream(ctx, n); err != nil || !begun {
			t.Fatal(begun, err)
		}
		if err := (&Dreamer{store: b.r, model: m, tokens: fixedToken{}, logger: types.logger, now: b.now}).tidy(ctx, DreamSettings{Model: "m/a", LimitUSD: 1}, &n); err != nil {
			t.Fatal(err)
		}
		return n
	}
}

// now is the clock of the database, so that a test does not depend on two clocks that agree.
func (b *memoryBoard) now() time.Time {
	b.t.Helper()
	var at time.Time
	if err := b.r.pool.QueryRow(context.Background(), `SELECT clock_timestamp()`).Scan(&at); err != nil {
		b.t.Fatal(err)
	}
	return at
}

// One repository whose request always fails takes no night from the others.
func TestPostgres_DreamGoesOnPastAFailure(t *testing.T) {
	b, night := tidyingNights(t)
	ctx := context.Background()
	bad, good := MemoryOwner{Repository: "github.com/acme/bad"}, MemoryOwner{Repository: "github.com/acme/good"}
	for _, o := range []MemoryOwner{good, bad} {
		for i := range 2 {
			b.add(b.memory(o, MemoryActive, fmt.Sprintf("%s %d", o.Repository, i), ""))
		}
	}
	asked := []string{}
	for day := range 4 {
		night(func(notes string) (string, error) {
			if strings.Contains(notes, "acme/bad") {
				asked = append(asked, "bad")
				return "", inference.ErrInvalidRequest
			}
			asked = append(asked, "good")
			return noChanges, nil
		})
		// Somebody works on the other repository every day.
		notes, err := b.r.OwnerMemories(ctx, b.tenant, good)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = b.r.ChangeMemory(ctx, b.tenant, notes[0].ID, notes[0].Version, "u", func(m *Memory) error { m.Reason = fmt.Sprint(day); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	// Both are asked about each night, in the order of the night before.
	if want := []string{"bad", "good", "bad", "good", "bad", "good", "bad", "good"}; !slices.Equal(asked, want) {
		t.Errorf("in four nights it asked about %v", asked)
	}
}

// Notes that a night did not get through come back the next night, and a model that never helps is not paid for ever.
func TestPostgres_DreamComesBackToNotes(t *testing.T) {
	useless := func(asked *int) nightModel {
		return func(string) (string, error) { *asked++; return "Sorry, I cannot help.", nil }
	}
	t.Run("an answer of no use", func(t *testing.T) {
		b, night := tidyingNights(t)
		own, asked := MemoryOwner{AgentTypeID: b.agent.ID}, 0
		m := b.add(b.memory(own, MemoryActive, "Lint first.", ""))
		b.add(b.memory(own, MemoryActive, "Run lint before tests.", ""))
		for range maxDreamTries + 2 {
			night(useless(&asked))
		}
		if asked != maxDreamTries {
			t.Errorf("asked %d times about the same notes, want %d", asked, maxDreamTries)
		}
		// Something new gives it another try, and an answer starts the count again.
		if _, err := b.r.ChangeMemory(context.Background(), b.tenant, m.ID, 1, "u", func(m *Memory) error { m.Reason = "New."; return nil }); err != nil {
			t.Fatal(err)
		}
		night(useless(&asked))
		night(useless(&asked))
		if asked != maxDreamTries+1 {
			t.Errorf("asked %d times after a change, want once more", asked)
		}
	})
	t.Run("more than a night may propose", func(t *testing.T) {
		b, night := tidyingNights(t)
		own, asked := MemoryOwner{AgentTypeID: b.agent.ID}, 0
		var changes []string
		for i := range maxDreamProposals + 2 {
			m := b.add(b.memory(own, MemoryActive, fmt.Sprintf("Note %d.", i), ""))
			changes = append(changes, fmt.Sprintf(`{"action":"replace","notes":[%q],"text":"Better %d","reason":"r"}`, m.ID, i))
		}
		model := func(string) (string, error) { asked++; return `{"changes":[` + strings.Join(changes, ",") + `]}`, nil }
		first, second := night(model), night(model)
		if first.Proposals != maxDreamProposals || first.Message != "It stopped at 5 proposals, the most for one night." {
			t.Errorf("the first night: %+v", first)
		}
		// What waits already is neither proposed again nor counted as an answer that broke a rule.
		if second.Proposals != 2 || second.Dropped != 0 || second.Message != "" {
			t.Errorf("the second night: %+v", second)
		}
		if night(model); asked != 2 {
			t.Errorf("asked %d times, want 2", asked)
		}
	})
}

// Nobody can open the notes of an agent that is deleted, so no model is paid to read them.
func TestPostgres_DreamLeavesDeletedAgents(t *testing.T) {
	b, night := tidyingNights(t)
	ctx := context.Background()
	own := MemoryOwner{AgentTypeID: b.agent.ID}
	m := b.add(b.memory(own, MemoryActive, "Lint first.", ""))
	b.add(b.memory(own, MemoryActive, "Run lint before tests.", ""))
	b.add(b.memory(ofShop, MemoryActive, "Never push to main.", ""))
	b.add(b.memory(ofShop, MemoryActive, "Open a pull request.", ""))
	run := b.run()
	if err := b.r.GiveMemories(ctx, run, givenAtStart, []Memory{*m}); err != nil {
		t.Fatal(err)
	}
	if err := b.r.PutFeedback(ctx, run, m.ID, FeedbackWrong, "It is gone.", false); err != nil {
		t.Fatal(err)
	}
	if _, err := b.r.pool.Exec(ctx, `UPDATE agent_types SET deleted_at = now() WHERE id = $1`, b.agent.ID); err != nil {
		t.Fatal(err)
	}
	var asked []string
	night(func(notes string) (string, error) { asked = append(asked, notes); return noChanges, nil })
	if len(asked) != 1 || !strings.Contains(asked[0], "Never push") {
		t.Errorf("it asked about %q, want the notes of the repository alone", asked)
	}
}

// A person corrects a note while the model thinks about its old text. The advice was about that one.
func TestPostgres_DreamAdvisesOnWhatItRead(t *testing.T) {
	b, night := tidyingNights(t)
	ctx := context.Background()
	m := b.add(b.memory(MemoryOwner{AgentTypeID: b.agent.ID}, MemoryActive, "Use the flag --old.", ""))
	run := b.run()
	if err := b.r.GiveMemories(ctx, run, givenAtStart, []Memory{*m}); err != nil {
		t.Fatal(err)
	}
	if err := b.r.PutFeedback(ctx, run, m.ID, FeedbackWrong, "The flag is gone.", false); err != nil {
		t.Fatal(err)
	}
	n := night(func(string) (string, error) {
		if _, err := b.r.ChangeMemory(ctx, b.tenant, m.ID, 1, "user-2", func(m *Memory) error { m.Text = "Use the flag --new."; return nil }); err != nil {
			t.Error(err)
		}
		return change("retire", "", "The flag is gone.", m.ID), nil
	})
	got, err := b.r.Memory(ctx, b.tenant, m.ID)
	if err != nil || got.Version != 2 || got.Advice != "" || n.Proposals != 0 || n.Dropped != 0 {
		t.Errorf("version %d carries the advice %q, %v; the night: %+v", got.Version, got.Advice, err, n)
	}
}
