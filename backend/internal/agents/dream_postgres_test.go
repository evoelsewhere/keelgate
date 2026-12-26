package agents

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestPostgres_Dreams(t *testing.T) {
	b, ctx := newMemoryBoard(t), context.Background()
	t.Cleanup(func() {
		_, _ = b.r.pool.Exec(ctx, `DELETE FROM memory_dreams WHERE tenant_id=$1`, b.tenant)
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
	for hour, want := range map[int]bool{17: false, 18: true, 23: true, 5: false} {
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
	owners := func(id string) []MemoryOwner {
		t.Helper()
		got, err := b.r.DreamOwners(ctx, b.tenant, id, 10)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := owners(night.ID); !slices.Equal(got, []MemoryOwner{own}) {
		t.Errorf("it looks at %+v", got)
	}

	// A proposal that stands for two notes retires them when a person accepts it, and no other.
	p := b.memory(own, MemoryProposed, "Lint, then run the tests.", "")
	p.Trust, p.DreamID, p.Replaces, p.Author = TrustAgent, night.ID, []string{first.ID, second.ID}, dreamAuthor
	proposal := b.add(p)
	if err = b.r.AdviseMemory(ctx, b.tenant, first.ID, "It is gone."); err != nil {
		t.Fatal(err)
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

	// The errors that several runs ended with, on the night after.
	if _, err = b.r.pool.Exec(ctx, `UPDATE memory_dreams SET started_at = now() - interval '1 hour' WHERE id = $1`, night.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = b.r.pool.Exec(ctx, `UPDATE memories SET updated_at = now() - interval '2 hours' WHERE tenant_id = $1`, b.tenant); err != nil {
		t.Fatal(err)
	}
	if got := owners("next"); len(got) != 0 {
		t.Errorf("nothing is new and it looks at %+v", got)
	}
	for i := range 3 {
		id := b.run()
		if _, err = b.r.AppendRunEvent(ctx, RunEvent{RunID: id, EventType: "run_error", Payload: []byte(`{"code":"x","message":"The prompt is too long."}`), CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if got := owners("next"); (len(got) == 1) != (i == 2) {
			t.Errorf("after %d runs it looks at %+v", i+1, got)
		}
	}
	repeated, err := b.r.RepeatedErrors(ctx, b.tenant, b.agent.ID, time.Now().Add(-time.Hour), 3)
	if err != nil || len(repeated) != 1 || repeated[0].Runs != 3 || len(repeated[0].RunIDs) != 3 || repeated[0].Message != "The prompt is too long." {
		t.Errorf("repeated %+v, %v", repeated, err)
	}
}
