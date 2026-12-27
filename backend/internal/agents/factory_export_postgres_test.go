package agents

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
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
		OpenedBy: ImportApprover{ID: "u", Name: "An"}, OpenedAt: time.Now().UTC().Truncate(time.Microsecond), items: []string{"agents/po"}, ceiling: []string{"triggers:write"},
	}
	if err := store.PutFactoryExport(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := store.PutFactoryExport(ctx, e); !errors.Is(err, errExportOpen) {
		t.Errorf("a second one = %v", err)
	}
	gone := e
	gone.FactoryID = uuid.NewString()
	if err := store.PutFactoryExport(ctx, gone); !errors.Is(err, ErrUnknownFactory) {
		t.Errorf("of a factory that is gone = %v", err)
	}
	claim := func() []FactoryExport {
		t.Helper()
		due, err := store.ClaimDueFactoryExports(ctx, time.Hour, 100)
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(due, func(d FactoryExport) bool { return d.TenantID != tenant })
	}
	if due := claim(); len(due) != 0 {
		t.Errorf("due at once = %+v", due)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE factory_exports SET next_check_at = now() WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	if due := claim(); len(due) != 1 || !slices.Equal(due[0].items, e.items) || !slices.Equal(due[0].ceiling, e.ceiling) || due[0].OpenedBy != e.OpenedBy {
		t.Errorf("due = %+v", due)
	}
	if due := claim(); len(due) != 0 {
		t.Errorf("claimed twice = %+v", due)
	}

	// Closed, it gives way to another one, which a late answer about the old one does not change.
	closed := e
	closed.State, closed.Error = exportClosed, "x"
	if err := store.SetFactoryExportState(ctx, closed); err != nil {
		t.Fatal(err)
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
