package agents

import (
	"context"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
)

func TestPostgres_SandboxImageStore(t *testing.T) {
	r, tenant := testEnvironmentRepo(t)
	ctx := context.Background()
	s := NewSandboxImageStore(r.pool)
	t.Cleanup(func() { _ = s.Delete(ctx, tenant, "acme-go") })

	if rec, err := s.Get(ctx, tenant, "acme-go"); err != nil || rec != nil {
		t.Fatalf("Get of a missing image = %+v, %v", rec, err)
	}
	rec := sandboximages.Record{TenantID: tenant, Namespace: "ns", Name: "acme-go", UID: "uid-1", Generation: 1,
		Spec: si.Spec{Image: "ghcr.io/acme/go:1"}, Status: si.Status{Image: "ghcr.io/acme/go:1", Digest: "sha256:a"}}
	if err := s.Put(ctx, rec); err != nil {
		t.Fatal(err)
	}
	rec.Generation, rec.Status.Digest = 2, "sha256:b"
	if err := s.Put(ctx, rec); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, tenant, "acme-go")
	if err != nil || got == nil || got.Generation != 2 || got.Status.Digest != "sha256:b" || got.Spec.Image != rec.Spec.Image {
		t.Fatalf("Get after a replace = %+v, %v", got, err)
	}
	if list, err := s.List(ctx, tenant); err != nil || len(list) != 1 {
		t.Errorf("List = %+v, %v; want one image", list, err)
	}
	warmOnes := func() int {
		t.Helper()
		list, err := s.ListWarm(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(slices.DeleteFunc(list, func(r sandboximages.Record) bool { return r.TenantID != tenant }))
	}
	if n := warmOnes(); n != 0 {
		t.Errorf("ListWarm holds %d images of the tenant, want none", n)
	}
	rec.Spec.Warm = true
	if err := s.Put(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if n := warmOnes(); n != 1 {
		t.Errorf("ListWarm holds %d images of the tenant, want one", n)
	}
	if list, err := s.List(ctx, tenant+"-other"); err != nil || len(list) != 0 {
		t.Errorf("List of another tenant = %+v, %v; want none", list, err)
	}
	if err := s.Delete(ctx, tenant, "acme-go"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, tenant, "acme-go"); err != nil {
		t.Errorf("Delete of a missing image = %v, want nil", err)
	}
}
