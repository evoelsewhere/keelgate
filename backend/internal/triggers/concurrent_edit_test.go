package triggers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
)

// racedSources runs hook after the service read a source and before it writes
// it, so that the hook's edit lands in between.
type racedSources struct {
	sourceStore
	hook func()
}

func (r *racedSources) GetSource(ctx context.Context, tenantID, id string) (*WebhookSource, error) {
	src, err := r.sourceStore.GetSource(ctx, tenantID, id)
	if err == nil && r.hook != nil {
		r.hook()
	}
	return src, err
}

// once runs hook for the first read only: the hook's own edit reads too.
func once(hook func()) func() {
	done := false
	return func() {
		if !done {
			done = true
			hook()
		}
	}
}

func TestUpdateSource_AToggleKeepsASecretRotatedMeanwhile(t *testing.T) {
	_, deps := newTestService(t)
	ctx := context.Background()
	src, err := createGeneric(t, deps.sources, hmacConfig("X-Signature", "", ""), "leaked")
	if err != nil {
		t.Fatal(err)
	}
	raced := *deps.sources
	raced.repo = &racedSources{sourceStore: deps.sources.repo, hook: once(func() {
		if _, err := deps.sources.UpdateSource(ctx, testTenant, src.ID, UpdateSourceRequest{RotateSecret: true, SigningSecret: "fresh"}); err != nil {
			t.Errorf("rotate: %v", err)
		}
	})}

	off := false
	got, err := raced.UpdateSource(ctx, testTenant, src.ID, UpdateSourceRequest{Enabled: &off})

	if err != nil || got.Enabled {
		t.Fatalf("turn off = %+v, %v; want the source off", got, err)
	}
	if secret := storedSecret(t, deps, src.ID); secret != "fresh" {
		t.Errorf("secret = %q, want the rotated one", secret)
	}
}

func TestUpdateSource_ARowThatKeepsChangingIsAConflict(t *testing.T) {
	_, deps := newTestService(t)
	ctx := context.Background()
	src, err := createGeneric(t, deps.sources, hmacConfig("X-Signature", "", ""), "s")
	if err != nil {
		t.Fatal(err)
	}
	attempts := 0
	raced := *deps.sources
	raced.repo = &racedSources{sourceStore: deps.sources.repo, hook: func() {
		attempts++
		stored, _ := deps.repo.GetSource(ctx, testTenant, src.ID)
		if err := deps.repo.UpdateSource(ctx, stored); err != nil {
			t.Errorf("other edit: %v", err)
		}
	}}

	off := false
	_, err = raced.UpdateSource(ctx, testTenant, src.ID, UpdateSourceRequest{Enabled: &off})

	if !errors.Is(err, ErrSourceConflict) || attempts != 3 {
		t.Errorf("err = %v after %d attempts, want ErrSourceConflict after 3", err, attempts)
	}
	if stored, _ := deps.repo.GetSource(ctx, testTenant, src.ID); !stored.Enabled {
		t.Error("a refused edit was stored")
	}
}

type racedTriggers struct {
	triggerStore
	hook func()
}

func (r *racedTriggers) GetTrigger(ctx context.Context, tenantID, id string) (*Trigger, error) {
	t, err := r.triggerStore.GetTrigger(ctx, tenantID, id)
	if err == nil && r.hook != nil {
		r.hook()
	}
	return t, err
}

// triggerUnderEdit is a webhook trigger and a service whose first read of it
// is followed by hook.
func triggerUnderEdit(t *testing.T, hook func(deps *testDeps, id string)) (*testDeps, *TriggerService, *Trigger) {
	t.Helper()
	_, deps := newTestService(t)
	src := mustSource(t, deps.sources)
	tr := mustTrigger(t, deps.triggers, src.ID, map[string][]string{"action": {"opened"}}, "old")
	raced := *deps.triggers
	raced.repo = &racedTriggers{triggerStore: deps.triggers.repo, hook: once(func() { hook(deps, tr.ID) })}
	return deps, &raced, tr
}

func TestUpdateTrigger_ARenameKeepsAFilterAddedMeanwhile(t *testing.T) {
	ctx := context.Background()
	deps, raced, tr := triggerUnderEdit(t, func(deps *testDeps, id string) {
		if _, err := deps.triggers.UpdateTrigger(ctx, testTenant, id, nil, UpdateTriggerRequest{
			MatchCondition: map[string][]string{"env": {"staging"}},
		}); err != nil {
			t.Errorf("add the filter: %v", err)
		}
	})

	name := "renamed"
	if _, err := raced.UpdateTrigger(ctx, testTenant, tr.ID, nil, UpdateTriggerRequest{Name: &name}); err != nil {
		t.Fatalf("rename: %v", err)
	}

	got, _ := deps.repo.GetTrigger(ctx, testTenant, tr.ID)
	if got.Name != name || len(got.MatchCondition["env"]) != 1 {
		t.Errorf("name = %q, filter = %v; want both edits", got.Name, got.MatchCondition)
	}
}

func TestUpdateTrigger_APromptEditKeepsAnAutomaticPause(t *testing.T) {
	ctx := context.Background()
	deps, raced, tr := triggerUnderEdit(t, func(deps *testDeps, id string) {
		if err := deps.repo.AutoPause(ctx, id); err != nil {
			t.Errorf("auto-pause: %v", err)
		}
	})

	prompt := "new"
	if _, err := raced.UpdateTrigger(ctx, testTenant, tr.ID, nil, UpdateTriggerRequest{PromptTemplate: &prompt}); err != nil {
		t.Fatalf("edit the prompt: %v", err)
	}

	got, _ := deps.repo.GetTrigger(ctx, testTenant, tr.ID)
	if got.PromptTemplate != prompt || got.Enabled || got.AutoPausedAt == nil {
		t.Errorf("prompt = %q, enabled = %v, paused at %v", got.PromptTemplate, got.Enabled, got.AutoPausedAt)
	}
}

func TestUpdateTrigger_ARowThatKeepsChangingIsAConflict(t *testing.T) {
	ctx := context.Background()
	_, deps := newTestService(t)
	src := mustSource(t, deps.sources)
	tr := mustTrigger(t, deps.triggers, src.ID, map[string][]string{"action": {"opened"}}, "old")
	attempts := 0
	raced := *deps.triggers
	raced.repo = &racedTriggers{triggerStore: deps.triggers.repo, hook: func() {
		attempts++
		stored, _ := deps.repo.GetTrigger(ctx, testTenant, tr.ID)
		if err := deps.repo.UpdateTrigger(ctx, stored, false, false); err != nil {
			t.Errorf("other edit: %v", err)
		}
	}}

	name := "renamed"
	_, err := raced.UpdateTrigger(ctx, testTenant, tr.ID, nil, UpdateTriggerRequest{Name: &name})

	if !errors.Is(err, ErrTriggerConflict) || attempts != 3 {
		t.Errorf("err = %v after %d attempts, want ErrTriggerConflict after 3", err, attempts)
	}
	if stored, _ := deps.repo.GetTrigger(ctx, testTenant, tr.ID); stored.Name == name {
		t.Error("a refused edit was stored")
	}
}

// A replaced grant has its own guard, which answers at the first conflict: the
// new grant must not stay behind, and no second one is made.
func TestUpdateTrigger_AGrantReplacementRacedByARenameIsAConflict(t *testing.T) {
	ctx := context.Background()
	_, deps, _, src := routedHarness(t)
	tr := mustRouted(t, deps, src.ID, nil)
	oldGrant := *deps.repo.triggers[tr.ID].GrantID
	attempts := 0
	deps.repo.beforeGrantUpdate = func() {
		attempts++
		stored, _ := deps.repo.GetTrigger(ctx, testTenant, tr.ID)
		stored.Name = "renamed by another request"
		if err := deps.repo.UpdateTrigger(ctx, stored, false, false); err != nil {
			t.Errorf("rename: %v", err)
		}
	}

	_, err := deps.triggers.UpdateTrigger(ctx, testTenant, tr.ID, routingClaims, UpdateTriggerRequest{
		Routing: routingReq(func(r *RoutingConfig) { r.Candidates = []string{"at-a", "at-b"} }),
	})

	if !errors.Is(err, ErrTriggerConflict) || attempts != 1 {
		t.Fatalf("err = %v after %d attempts, want ErrTriggerConflict after 1", err, attempts)
	}
	newGrant := fmt.Sprintf("grant-%d", deps.policy.counter)
	if !slices.Contains(deps.policy.deleted, newGrant) || slices.Contains(deps.policy.deleted, oldGrant) {
		t.Errorf("deleted = %v, want only the new grant %s", deps.policy.deleted, newGrant)
	}
	if got := deref(deps.repo.triggers[tr.ID].GrantID); got != oldGrant {
		t.Errorf("stored grant = %s, want %s", got, oldGrant)
	}
}
