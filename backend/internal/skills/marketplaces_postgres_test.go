package skills

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

func TestPostgres_Marketplaces(t *testing.T) {
	inRolledBackTx(t, func(ctx context.Context, _ *BundlePostgres, pool *storage.Pool, tenant string) {
		r := NewMarketplacePostgres(pool)
		m := ConsoleMarketplace{TenantID: tenant, Slug: "team", Origin: originInternal, Owner: "Acme", Repo: "Skills", Integration: "acme"}
		created, err := r.CreateMarketplace(ctx, m)
		if err != nil {
			t.Fatal(err)
		}
		// One slug and one repository per tenant, whatever the case.
		for _, taken := range []ConsoleMarketplace{
			{TenantID: tenant, Slug: "team", Origin: originInternal, Owner: "acme", Repo: "other", Integration: "acme"},
			{TenantID: tenant, Slug: "again", Origin: originInternal, Owner: "acme", Repo: "skills", Integration: "acme"},
		} {
			if _, err := r.CreateMarketplace(ctx, taken); !errors.Is(err, ErrMarketplaceExists) {
				t.Errorf("create %s %s = %v, want ErrMarketplaceExists", taken.Slug, taken.Repo, err)
			}
		}
		other := m
		other.TenantID = tenant + "-other"
		if _, err := r.CreateMarketplace(ctx, other); err != nil {
			t.Errorf("same repository in another tenant: %v", err)
		}
		if _, err := r.GetMarketplace(ctx, tenant+"-none", "team"); !errors.Is(err, ErrMarketplaceNotFound) {
			t.Errorf("another tenant's read = %v", err)
		}

		change := *created
		change.Ref = "release"
		if _, err := r.UpdateMarketplace(ctx, change, created.UpdatedAt.Add(-time.Second)); !errors.Is(err, ErrMarketplaceChanged) {
			t.Errorf("stale update = %v, want ErrMarketplaceChanged", err)
		}
		updated, err := r.UpdateMarketplace(ctx, change, created.UpdatedAt)
		if err != nil || updated.Ref != "release" {
			t.Fatalf("update = %+v, %v", updated, err)
		}
		// An unchanged update records nothing.
		if _, err := r.UpdateMarketplace(ctx, *updated, updated.UpdatedAt); err != nil {
			t.Fatal(err)
		}
		all, err := r.AllMarketplaces(ctx)
		if err != nil || !slices.ContainsFunc(all, func(row ConsoleMarketplace) bool { return row.ID == created.ID && row.Ref == "release" }) {
			t.Errorf("all = %+v, %v", all, err)
		}
		if err := r.DeleteMarketplace(ctx, tenant, "team"); err != nil {
			t.Fatal(err)
		}
		if err := r.DeleteMarketplace(ctx, tenant, "team"); !errors.Is(err, ErrMarketplaceNotFound) {
			t.Errorf("second delete = %v", err)
		}
		want := []string{"skills.marketplace.created.v1", "skills.marketplace.updated.v1", "skills.marketplace.deleted.v1"}
		if got := outboxTypes(t, ctx, pool, tenant); !slices.Equal(got, want) {
			t.Errorf("events = %v, want %v", got, want)
		}
	})
}
