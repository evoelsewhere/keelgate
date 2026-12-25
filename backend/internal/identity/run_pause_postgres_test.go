package identity

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// One pause at a time, whoever presses first. Pausing again keeps its start, an end counts once, and a pause whose time has
// passed is off with nobody ending it.
func TestPostgres_RunPause(t *testing.T) {
	raw, _, _, _ := testSwitchRepos(t)
	repo := NewPostgresRunPauseRepository(storage.NewPool(raw))
	ctx := context.Background()
	clear := func() {
		if _, err := raw.Exec(context.Background(), `DELETE FROM run_pause`); err != nil {
			t.Error(err)
		}
	}
	clear()
	t.Cleanup(clear)
	var mu sync.Mutex
	recorded := 0
	record := func(context.Context, RunPause) error {
		mu.Lock()
		defer mu.Unlock()
		recorded++
		return nil
	}
	current := func() *RunPause {
		t.Helper()
		p, err := repo.Current(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	var wg sync.WaitGroup
	for _, reason := range []string{"one", "two"} {
		wg.Go(func() {
			if _, err := repo.Pause(ctx, reason, 120, record); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	first := current()
	if first == nil || first.EndsAt.Sub(first.StartedAt).Round(time.Minute) != 2*time.Hour || recorded != 2 {
		t.Fatalf("pause = %+v with %d records", first, recorded)
	}
	again, err := repo.Pause(ctx, "longer", 1440, record)
	if err != nil || again.Reason != "longer" || !again.StartedAt.Equal(first.StartedAt) || time.Until(again.EndsAt) < 23*time.Hour {
		t.Errorf("paused again = %+v, %v, want the first start and the new end", again, err)
	}
	failed := errors.New("no event")
	if _, err := repo.Pause(ctx, "lost", 1, func(context.Context, RunPause) error { return failed }); !errors.Is(err, failed) || current().Reason != "longer" {
		t.Errorf("a pause without its event = %v, pause %+v", err, current())
	}

	recorded = 0
	for range 2 {
		wg.Go(func() {
			if err := repo.End(ctx, record); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if p := current(); p != nil || recorded != 1 {
		t.Errorf("after two ends: pause %+v, %d records, want none and 1", p, recorded)
	}
	if _, err := repo.Pause(ctx, "short", 1, record); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(ctx, `UPDATE run_pause SET ends_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	if p := current(); p != nil {
		t.Errorf("pause after its time = %+v", p)
	}
	if n, err := repo.RunsAtWork(ctx); err != nil || n < 0 {
		t.Errorf("runs at work = %d, %v", n, err)
	}
}

// Only what a deployment would cut off is at work.
func TestPostgres_RunsAtWork(t *testing.T) {
	raw, _, _, _ := testSwitchRepos(t)
	repo := NewPostgresRunPauseRepository(storage.NewPool(raw))
	ctx := context.Background()
	const agent = "run-pause-test"
	clear := func() {
		_, _ = raw.Exec(context.Background(), `DELETE FROM runs WHERE agent_type_id = $1`, agent)
		_, _ = raw.Exec(context.Background(), `DELETE FROM agent_types WHERE id = $1`, agent)
	}
	clear()
	t.Cleanup(clear)
	if _, err := raw.Exec(ctx, `INSERT INTO agent_types (id, tenant_id, name, slug, state) VALUES ($1, $1, $1, $1, 'active')`, agent); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		t.Helper()
		n, err := repo.RunsAtWork(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, tc := range []struct {
		state   string
		claimed bool
		atWork  int
	}{
		{"starting", false, 1}, {"active", false, 1}, {"completing", false, 1}, {"pending", true, 1},
		{"pending", false, 0}, {"idle", false, 0}, {"completed", false, 0}, {"failed", false, 0},
	} {
		before := count()
		if _, err := raw.Exec(ctx, `INSERT INTO runs (id, tenant_id, agent_type_id, state, created_by, created_at, updated_at, claimed_at)
			VALUES (gen_random_uuid()::text, 't', $1, $2, 'u', now(), now(), CASE WHEN $3 THEN now() END)`, agent, tc.state, tc.claimed); err != nil {
			t.Fatal(err)
		}
		if got := count() - before; got != tc.atWork {
			t.Errorf("%s (claimed %v) counts %d, want %d", tc.state, tc.claimed, got, tc.atWork)
		}
	}
}
