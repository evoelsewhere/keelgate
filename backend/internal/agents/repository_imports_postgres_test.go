package agents

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

func TestPostgres_RepositoryImports(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	s := NewRepositoryImportStore(r.pool)
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM repository_imports WHERE tenant_id = $1`, tenant) })

	imp := RepositoryImport{ID: uuid.NewString(), TenantID: tenant, Name: "Factory", Connection: "github-acme", Repository: "acme/Agents", Follow: true,
		StartDisabled: true, ceiling: []string{"triggers:write"}, ApprovedBy: ImportApprover{ID: "u-1", Name: "An"}, ApprovedAt: time.Now()}
	if err := s.InsertRepositoryImport(ctx, imp, time.Hour); err != nil {
		t.Fatal(err)
	}
	again := imp
	again.ID, again.Repository = uuid.NewString(), "acme/agents"
	if err := s.InsertRepositoryImport(ctx, again, time.Hour); !errors.Is(err, errRepositoryImported) {
		t.Errorf("the same repository in another case = %v", err)
	}

	got, err := s.GetRepositoryImport(ctx, tenant, imp.ID)
	if err != nil || got.Items == nil || len(got.Items) != 0 || !slices.Equal(got.ceiling, imp.ceiling) || got.CheckedAt != nil || got.ApprovedBy != imp.ApprovedBy {
		t.Fatalf("read = %+v, %v", got, err)
	}
	for _, id := range []string{"not-a-uuid", uuid.NewString()} {
		if _, err := s.GetRepositoryImport(ctx, tenant, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("read %s = %v", id, err)
		}
	}
	if _, err := s.GetRepositoryImport(ctx, "another", imp.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("read by another tenant = %v", err)
	}

	// As a new import with nothing to take over is saved.
	got.Items = nil
	if err := s.SaveRepositoryImport(ctx, got); err != nil {
		t.Fatalf("save without items: %v", err)
	}
	stale := *got
	now := time.Now().Truncate(time.Microsecond)
	got.Commit, got.fingerprint, got.Settled, got.CheckedAt = "abc", "f1", true, &now
	if got.Flow != nil || got.Description != "" {
		t.Errorf("a new import has the flow %+v", got.Flow)
	}
	got.Description, got.Flow = "Decides.", &repoimport.Flow{Lanes: []string{"Work"}, Steps: []repoimport.FlowStep{
		{ID: "decide", Title: "Decide", Kind: repoimport.StepDecide, Lane: "Work", Next: []repoimport.FlowLink{{Step: "done", Note: "yes"}}, ReturnsTo: &repoimport.FlowLink{Step: "done"}}}}
	got.Items = []ImportItem{{Kind: declarative.KindAgents, Name: "po", ID: "a1", Generation: 1 << 62, Outcome: declarative.OutcomeProjected, Ready: true}}
	if err := s.SaveRepositoryImport(ctx, got); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRepositoryImport(ctx, &stale); !errors.Is(err, ErrConflict) {
		t.Errorf("a write over a newer one = %v, want ErrConflict", err)
	}
	list, err := s.ListRepositoryImports(ctx, tenant)
	if err != nil || len(list) != 1 || !slices.Equal(list[0].Items, got.Items) || list[0].fingerprint != "f1" || !list[0].CheckedAt.Equal(now) ||
		list[0].Description != "Decides." || !reflect.DeepEqual(list[0].Flow, got.Flow) {
		t.Fatalf("list = %+v, %v", list, err)
	}

	mine := func() int {
		t.Helper()
		claimed, err := s.ClaimDueRepositoryImports(ctx, time.Hour, time.Hour, 100)
		if err != nil {
			t.Fatal(err)
		}
		return len(slices.DeleteFunc(claimed, func(i RepositoryImport) bool { return i.ID != imp.ID }))
	}
	due := func() {
		t.Helper()
		if _, err := r.pool.Exec(ctx, `UPDATE repository_imports SET next_check_at = now() - interval '1 hour' WHERE id = $1`, imp.ID); err != nil {
			t.Fatal(err)
		}
	}
	due()
	if n := mine(); n != 0 {
		t.Error("a new import was claimed while its creator applies it")
	}
	if _, err := s.LockRepositoryImport(ctx, tenant, imp.ID, time.Hour); !errors.Is(err, errImportBusy) {
		t.Errorf("lock of a held import = %v", err)
	}
	if err := s.UnlockRepositoryImport(ctx, &stale); err != nil {
		t.Fatal(err)
	}
	if n := mine(); n != 0 {
		t.Error("a writer that is no longer current unlocked the import")
	}
	if err := s.UnlockRepositoryImport(ctx, got); err != nil {
		t.Fatal(err)
	}
	if first, second := mine(), mine(); first != 1 || second != 0 {
		t.Errorf("claimed %d then %d, want one and then none", first, second)
	}
	if err := s.SaveRepositoryImport(ctx, got); !errors.Is(err, ErrConflict) {
		t.Errorf("a write after another writer took the import = %v, want ErrConflict", err)
	}
	// The worker that claimed it is gone: its lease ends and the next writer takes over.
	if _, err := r.pool.Exec(ctx, `UPDATE repository_imports SET busy_until = now() WHERE id = $1`, imp.ID); err != nil {
		t.Fatal(err)
	}
	if got, err = s.LockRepositoryImport(ctx, tenant, imp.ID, time.Hour); err != nil || got.Commit != "abc" {
		t.Fatalf("lock after the lease = %+v, %v", got, err)
	}
	if _, err := s.LockRepositoryImport(ctx, tenant, uuid.NewString(), time.Hour); !errors.Is(err, ErrNotFound) {
		t.Errorf("lock of no import = %v", err)
	}
	got.Follow = false
	if err := s.SaveRepositoryImport(ctx, got); err != nil {
		t.Fatal(err)
	}
	if err := s.UnlockRepositoryImport(ctx, got); err != nil {
		t.Fatal(err)
	}
	due()
	if n := mine(); n != 0 {
		t.Error("a finished import that does not follow its branch was claimed")
	}
	if got, err = s.LockRepositoryImport(ctx, tenant, imp.ID, time.Hour); err != nil {
		t.Fatal(err)
	}
	got.Settled = false
	if err := errors.Join(s.SaveRepositoryImport(ctx, got), s.UnlockRepositoryImport(ctx, got)); err != nil {
		t.Fatal(err)
	}
	due()
	if n := mine(); n != 1 {
		t.Error("an unfinished import that does not follow its branch was not claimed")
	}
	if err := s.DeleteRepositoryImport(ctx, tenant, imp.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListRepositoryImports(ctx, tenant); len(list) != 0 {
		t.Errorf("after a delete = %+v", list)
	}
}

func TestPostgres_TakeOverAndRelease(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM environments WHERE tenant_id = $1`, tenant) })
	at := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	env := Environment{ID: uuid.NewString(), TenantID: tenant, Slug: "dev", Name: "Dev", EgressHosts: []string{}}
	if err := r.CreateEnvironment(ctx, env); err != nil {
		t.Fatal(err)
	}
	read := func(kind string) (source, uid string) {
		t.Helper()
		if kind == declarative.KindAgents {
			got, err := r.GetAgentTypeBySlug(ctx, tenant, at.Slug)
			if err != nil {
				t.Fatal(err)
			}
			return got.Source, got.ResourceUID
		}
		got, err := r.GetEnvironmentBySlug(ctx, tenant, "dev")
		if err != nil {
			t.Fatal(err)
		}
		return got.Source, got.ResourceUID
	}
	longer := Environment{ID: uuid.NewString(), TenantID: tenant, Slug: "dev-2", Name: "Dev 2", EgressHosts: []string{}}
	if err := r.CreateEnvironment(ctx, longer); err != nil {
		t.Fatal(err)
	}
	uid := func(slug string) string {
		return declarative.RepositoryUID("imp-1", declarative.KindEnvironments, slug)
	}
	held := func(kind, slug string) heldRow {
		t.Helper()
		if kind == declarative.KindAgents {
			got, err := r.GetAgentTypeBySlug(ctx, tenant, slug)
			if err != nil {
				t.Fatal(err)
			}
			return heldAgent(*got)
		}
		got, err := r.GetEnvironmentBySlug(ctx, tenant, slug)
		if err != nil {
			t.Fatal(err)
		}
		return heldEnvironment(*got)
	}
	if err := errors.Join(r.TakeOverRow(ctx, declarative.KindEnvironments, tenant, held(declarative.KindEnvironments, "dev-2"), uid("dev-2")), r.ReleaseRows(ctx, declarative.KindEnvironments, tenant, uid("dev"))); err != nil {
		t.Fatal(err)
	}
	if got, err := r.GetEnvironmentBySlug(ctx, tenant, "dev-2"); err != nil || got.Source != declarative.SourceDeclared {
		t.Errorf("the release of dev reached dev-2: %+v, %v", got, err)
	}
	for kind, slug := range map[string]string{declarative.KindAgents: at.Slug, declarative.KindEnvironments: "dev"} {
		uid := declarative.RepositoryUID("imp-1", kind, slug)
		row := held(kind, slug)
		changed, moved, other := row, row, row
		changed.updatedAt, moved.factoryID, other.id = row.updatedAt.Add(-time.Second), "f-9", uuid.NewString()
		for name, stale := range map[string]heldRow{"changed": changed, "moved": moved, "another": other} {
			if name == "moved" && kind != declarative.KindAgents {
				continue
			}
			if err := r.TakeOverRow(ctx, kind, tenant, stale, uid); !errors.Is(err, ErrConflict) {
				t.Errorf("%s that is %s since it was read = %v", kind, name, err)
			}
		}
		if err := r.TakeOverRow(ctx, kind, tenant, row, uid); err != nil {
			t.Fatal(err)
		}
		if source, got := read(kind); source != declarative.SourceDeclared || got != uid {
			t.Errorf("%s taken over = %s %s", kind, source, got)
		}
		if err := r.TakeOverRow(ctx, kind, tenant, held(kind, slug), "other"); !errors.Is(err, ErrConflict) {
			t.Errorf("%s taken over twice = %v", kind, err)
		}
		if err := r.ReleaseRows(ctx, kind, tenant, declarative.RepositoryUIDs("imp-2")); err != nil {
			t.Fatal(err)
		}
		if source, _ := read(kind); source != declarative.SourceDeclared {
			t.Errorf("%s was released with another import", kind)
		}
		if err := r.ReleaseRows(ctx, kind, tenant, declarative.RepositoryUIDs("imp-1")); err != nil {
			t.Fatal(err)
		}
		if source, got := read(kind); source != declarative.SourceAPI || strings.TrimSpace(got) != "" {
			t.Errorf("%s released = %s %q", kind, source, got)
		}
	}
}

// The life of an import on the real store: created, followed, turned off and disconnected.
func TestPostgres_RepositoryImportService(t *testing.T) {
	r, _ := testRunRepo(t)
	ctx := context.Background()
	h := newImports(t)
	store := NewRepositoryImportStore(r.pool)
	h.RepositoryImportService.store = store
	clean := func() { _, _ = r.pool.Exec(ctx, `DELETE FROM repository_imports WHERE tenant_id = 't-1'`) }
	clean()
	t.Cleanup(clean)

	imp := h.create(t, true)
	if !imp.Settled || len(imp.Items) != 3 {
		t.Fatalf("import = %+v", imp)
	}
	due := func() {
		t.Helper()
		if _, err := r.pool.Exec(ctx, `UPDATE repository_imports SET next_check_at = now() WHERE id = $1`, imp.ID); err != nil {
			t.Fatal(err)
		}
		h.tick(ctx)
	}
	h.push(map[string]string{"keelgate/t.yaml": ""})
	due()
	got, err := h.Get(ctx, "t-1", imp.ID)
	if err != nil || got.Commit != "sha-2" || len(got.Items) != 2 || !got.Settled || got.Error != "" {
		t.Fatalf("after a sync = %+v, %v", got, err)
	}
	h.push(map[string]string{"keelgate.yml": ""})
	due()
	if got, _ = h.Get(ctx, "t-1", imp.ID); got.Error == "" || len(got.Items) != 2 {
		t.Errorf("without keelgate.yml = %+v", got)
	}
	if off, err := h.SetFollow(personContext(), "t-1", imp.ID, false, ImportApprover{}); err != nil || off.Follow {
		t.Errorf("turn off = %+v, %v", off, err)
	}
	if err := h.Disconnect(personContext(), "t-1", imp.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Get(ctx, "t-1", imp.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("after a disconnect = %v", err)
	}
}
