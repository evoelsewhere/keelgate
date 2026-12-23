package agents

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
)

type fakeImageRecords map[string][]sandboximages.Record

func (f fakeImageRecords) Get(_ context.Context, tenantID, name string) (*sandboximages.Record, error) {
	i := slices.IndexFunc(f[tenantID], func(r sandboximages.Record) bool { return r.Name == name })
	if i < 0 {
		return nil, nil
	}
	return &f[tenantID][i], nil
}

func (f fakeImageRecords) List(_ context.Context, tenantID string) ([]sandboximages.Record, error) {
	return f[tenantID], nil
}

func TestSandboxImageCatalog(t *testing.T) {
	ctx := context.Background()
	records := fakeImageRecords{"acme": {{TenantID: "acme", Name: "acme-go", Spec: si.Spec{Image: "ghcr.io/acme/go:1"}}}}
	c := NewSandboxImageCatalog(records, "keelgate-t-", brand.MustNew("Acme"), "local/sandbox-base:dev", map[string]string{"go": "local/sandbox-go:dev"})

	// The base image needs no declaration and no digest: it runs by the reference the install configured.
	base, err := c.SandboxImage(ctx, "keelgate-t-acme", si.BaseName)
	if err != nil || !base.Valid() || base.PinnedRef() != "local/sandbox-base:dev" {
		t.Fatalf("base image = %+v, %v", base, err)
	}
	if img, err := c.SandboxImage(ctx, "keelgate-t-acme", "acme-go"); err != nil || img.Valid() {
		t.Errorf("declared image without a verdict = %+v, %v; want it found and not valid", img, err)
	}
	// Another tenant's image does not exist here.
	if _, err := c.SandboxImage(ctx, "keelgate-t-other", "acme-go"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another tenant's image: err = %v, want ErrNotFound", err)
	}
	// A bundled image without a reference is not offered.
	if _, err := c.SandboxImage(ctx, "keelgate-t-acme", "keelgate-node"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unconfigured bundled image: err = %v, want ErrNotFound", err)
	}
	imgs, err := c.SandboxImages(ctx, "keelgate-t-acme")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, img := range imgs {
		names = append(names, img.Name)
	}
	if want := []string{si.BaseName, "keelgate-go", "acme-go"}; !slices.Equal(names, want) {
		t.Errorf("images = %v, want %v", names, want)
	}
}
