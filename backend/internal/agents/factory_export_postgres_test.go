package agents

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

func TestPostgres_FactoryExports(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	store := NewRepositoryImportStore(r.pool)
	t.Cleanup(func() {
		for _, table := range []string{"factories", "factory_exports"} {
			_, _ = r.pool.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id = $1`, tenant)
		}
	})
	f := Factory{ID: uuid.NewString(), TenantID: tenant, Name: "Support", CreatedAt: time.Now()}
	if err := store.InsertFactory(ctx, f, "u"); err != nil {
		t.Fatal(err)
	}
	e := FactoryExport{
		FactoryID: f.ID, TenantID: tenant, Connection: "gh", Repository: "acme/shop", Branch: "main", Number: 7, URL: "https://github.com/acme/shop/pull/7", State: exportOpen,
		OpenedBy: ImportApprover{ID: "u", Name: "An"}, OpenedAt: time.Now().UTC().Truncate(time.Microsecond), held: map[string]declarative.TakeOver{"agents/po": {ID: "a-1", State: "s-1"}}, ceiling: []string{"triggers:write"},
	}
	reserve := func(lease time.Duration) error { return store.ReserveFactoryExport(ctx, tenant, f.ID, lease) }
	// One request opens the pull request. When that fails, or the process dies, the next one may.
	if first, second := reserve(time.Hour), reserve(time.Hour); first != nil || !errors.Is(second, errExportOpening) {
		t.Errorf("two reservations = %v, %v", first, second)
	}
	if err := errors.Join(store.FreeFactoryExport(ctx, tenant, f.ID), reserve(0), reserve(time.Hour)); err != nil {
		t.Errorf("after one that was freed and one that ended = %v", err)
	}
	if err := store.PutFactoryExport(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := store.PutFactoryExport(ctx, e); !errors.Is(err, errExportOpen) {
		t.Errorf("a second one = %v", err)
	}
	if err := reserve(time.Hour); !errors.Is(err, errExportOpen) {
		t.Errorf("a reservation beside an open one = %v", err)
	}
	if err := store.ReserveFactoryExport(ctx, tenant, uuid.NewString(), time.Hour); !errors.Is(err, ErrUnknownFactory) {
		t.Errorf("a reservation for no factory = %v", err)
	}
	gone := e
	gone.FactoryID = uuid.NewString()
	if err := store.PutFactoryExport(ctx, gone); !errors.Is(err, ErrUnknownFactory) {
		t.Errorf("of a factory that is gone = %v", err)
	}
	claim := func() []FactoryExport {
		t.Helper()
		due, err := store.ClaimDueFactoryExports(ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(due, func(d FactoryExport) bool { return d.TenantID != tenant })
	}
	if found := claim(); len(found) != 0 {
		t.Errorf("due at once = %+v", found)
	}
	due := func(set string) {
		t.Helper()
		if _, err := r.pool.Exec(ctx, `UPDATE factory_exports SET next_check_at = now()`+set+` WHERE tenant_id = $1`, tenant); err != nil {
			t.Fatal(err)
		}
	}
	due("")
	if found := claim(); len(found) != 1 || !maps.Equal(found[0].held, e.held) || !slices.Equal(found[0].ceiling, e.ceiling) || found[0].OpenedBy != e.OpenedBy {
		t.Errorf("due = %+v", found)
	}
	if found := claim(); len(found) != 0 {
		t.Errorf("claimed twice = %+v", found)
	}

	// Closed, it gives way to another one, which a late answer about the old one does not change.
	closed := e
	closed.State, closed.Error = exportClosed, "x"
	if err := store.SetFactoryExportState(ctx, closed); err != nil {
		t.Fatal(err)
	}
	// It can be opened again, so it is looked at for some weeks more.
	if found := claim(); len(found) != 0 {
		t.Errorf("due right after it was closed = %+v", found)
	}
	due("")
	if found := claim(); len(found) != 1 || found[0].State != exportClosed {
		t.Errorf("closed and due = %+v", found)
	}
	due(", closed_at = now() - interval '60 days'")
	if found := claim(); len(found) != 0 {
		t.Errorf("closed long ago = %+v", found)
	}
	if err := reserve(time.Hour); err != nil {
		t.Errorf("a reservation after a closed one = %v", err)
	}
	next := e
	next.Number, next.URL = 8, "https://github.com/acme/shop/pull/8"
	if err := store.PutFactoryExport(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err := store.SetFactoryExportState(ctx, closed); err != nil {
		t.Fatal(err)
	}
	all, err := store.FactoryExportsOf(ctx, tenant)
	if err != nil || len(all) != 1 || all[f.ID].Number != 8 || all[f.ID].State != exportOpen || all[f.ID].Error != "" {
		t.Errorf("exports = %+v, %v", all[f.ID], err)
	}
	if other, otherErr := store.FactoryExportsOf(ctx, "other-"+tenant); otherErr != nil || len(other) != 0 {
		t.Errorf("another tenant reads %v, %v", other, otherErr)
	}
	if err = store.DeleteFactory(ctx, tenant, f.ID, true); err != nil {
		t.Fatal(err)
	}
	if all, err = store.FactoryExportsOf(ctx, tenant); err != nil || len(all) != 0 {
		t.Errorf("after the factory is deleted = %v, %v", all, err)
	}
}

func TestPostgres_FactoryProposals(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	store := NewRepositoryImportStore(r.pool)
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM factory_proposals WHERE tenant_id = $1`, tenant) })
	factory := uuid.NewString()
	first := FactoryProposal{ID: uuid.NewString(), TenantID: tenant, FactoryID: factory, Kind: "agents", Name: "po", Title: "One", Number: 1, URL: "u/1", OpenedBy: ImportApprover{ID: "u", Name: "An"}, OpenedAt: time.Now().Add(-time.Hour).UTC().Truncate(time.Microsecond)}
	second := first
	second.ID, second.Title, second.OpenedAt = uuid.NewString(), "Two", first.OpenedAt.Add(time.Minute)
	for _, p := range []FactoryProposal{first, second} {
		if err := store.InsertFactoryProposal(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	all, err := store.FactoryProposalsOf(ctx, tenant)
	// The database gives the times in the zone of the machine.
	same := func(got, want FactoryProposal) bool {
		at := got.OpenedAt
		got.OpenedAt = want.OpenedAt
		return got == want && at.Equal(want.OpenedAt)
	}
	if err != nil || len(all[factory]) != 2 || !same(all[factory][0], second) || !same(all[factory][1], first) {
		t.Errorf("proposals = %+v, %v, want the newest first", all, err)
	}
	if n, countErr := store.CountFactoryProposals(ctx, tenant, factory); countErr != nil || n != 2 {
		t.Errorf("count = %d, %v", n, countErr)
	}
	if other, otherErr := store.FactoryProposalsOf(ctx, "other-"+tenant); otherErr != nil || len(other) != 0 {
		t.Errorf("another tenant reads %v, %v", other, otherErr)
	}
	if _, err = r.pool.Exec(ctx, `UPDATE factory_proposals SET next_check_at = now() WHERE id::text = $1`, first.ID); err != nil {
		t.Fatal(err)
	}
	mine := func() []FactoryProposal {
		due, claimErr := store.ClaimDueFactoryProposals(ctx, time.Hour, 100)
		if claimErr != nil {
			t.Fatal(claimErr)
		}
		return slices.DeleteFunc(due, func(p FactoryProposal) bool { return p.TenantID != tenant })
	}
	if due := mine(); len(due) != 1 || !same(due[0], first) {
		t.Errorf("due = %+v", due)
	}
	if due := mine(); len(due) != 0 {
		t.Errorf("claimed twice = %+v", due)
	}
	if err = store.DeleteFactoryProposal(ctx, tenant, first.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := store.CountFactoryProposals(ctx, tenant, factory); n != 1 {
		t.Errorf("after a merge = %d", n)
	}
}
