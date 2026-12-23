package agents

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
)

func consoleImageRecord(tenant, name string) sandboximages.Record {
	return sandboximages.Record{TenantID: tenant, Name: name, UID: "console:" + uuid.NewString(), Origin: sandboximages.OriginConsole,
		Version: 1, CreatedBy: "person", UpdatedBy: "person", SealedCredentials: "sealed", RegistryHost: "ghcr.io",
		Spec: si.Spec{Image: "ghcr.io/acme/go:1"}, Status: si.Status{Image: "ghcr.io/acme/go:1", Digest: "sha256:a"}}
}

// A file neither replaces, deletes nor takes the name of an image of the console, and a change is made on a version.
func TestPostgres_ConsoleSandboxImages(t *testing.T) {
	r, tenant := testEnvironmentRepo(t)
	ctx := context.Background()
	s := NewSandboxImageStore(r.pool)
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM sandbox_images WHERE tenant_id = $1`, tenant) })

	rec := consoleImageRecord(tenant, "go")
	if err := s.InsertConsole(ctx, rec); err != nil {
		t.Fatalf("InsertConsole: %v", err)
	}
	if err := s.InsertConsole(ctx, rec); !errors.Is(err, errImageNameTaken) {
		t.Errorf("second insert = %v", err)
	}
	file := sandboximages.Record{TenantID: tenant, Namespace: "ns", Name: "go", UID: "uid", Spec: si.Spec{Image: "ghcr.io/acme/file:1"}}
	if err := s.Put(ctx, file); !errors.Is(err, sandboximages.ErrNameHeld) {
		t.Errorf("Put over a console image = %v", err)
	}
	if err := s.Delete(ctx, tenant, "go"); err != nil {
		t.Fatal(err)
	}

	rec.Spec.Description = "Go."
	out, err := s.UpdateConsole(ctx, rec, false)
	if err != nil || out.Version != 2 {
		t.Fatalf("UpdateConsole = %+v, %v", out, err)
	}
	if _, err := s.UpdateConsole(ctx, rec, false); !errors.Is(err, errImageVersion) {
		t.Errorf("update on a stale version = %v", err)
	}
	if err := s.SetDownload(ctx, tenant, "go", "sha256:a", "no space"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, tenant, "go")
	if err != nil || got.DownloadError != "no space" || got.DownloadFailedAt == nil || got.Version != 2 || got.SealedCredentials != "sealed" {
		t.Errorf("Get = %+v, %v", got, err)
	}

	env := Environment{ID: uuid.NewString(), TenantID: tenant, Slug: "backend", Name: "Backend", SandboxImage: "go",
		EgressHosts: []string{}, Size: EnvironmentSize{CPU: "1", Memory: "1Gi", Disk: "1Gi"}, holdImage: true}
	if err := r.CreateEnvironment(ctx, env); err != nil {
		t.Fatalf("CreateEnvironment: %v", err)
	}
	var inUse *imageInUseError
	if err := s.DeleteConsole(ctx, tenant, "go"); !errors.As(err, &inUse) || !slices.Equal(inUse.Environments, []string{"backend"}) {
		t.Errorf("delete of a used image = %v", err)
	}
}

// A delete and an environment that takes the image at the same time never both succeed.
func TestPostgres_ConsoleSandboxImageDeleteRace(t *testing.T) {
	r, tenant := testEnvironmentRepo(t)
	ctx := context.Background()
	s := NewSandboxImageStore(r.pool)
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM sandbox_images WHERE tenant_id = $1`, tenant) })

	for i := range 20 {
		name := "img-" + uuid.NewString()[:8]
		if err := s.InsertConsole(ctx, consoleImageRecord(tenant, name)); err != nil {
			t.Fatal(err)
		}
		env := Environment{ID: uuid.NewString(), TenantID: tenant, Slug: "env-" + name, Name: name, SandboxImage: name,
			EgressHosts: []string{}, Size: EnvironmentSize{CPU: "1", Memory: "1Gi", Disk: "1Gi"}, holdImage: true}
		var created, deleted error
		var wg sync.WaitGroup
		wg.Go(func() { created = r.CreateEnvironment(ctx, env) })
		wg.Go(func() { deleted = s.DeleteConsole(ctx, tenant, name) })
		wg.Wait()
		var inUse *imageInUseError
		if deleted != nil && !errors.As(deleted, &inUse) {
			t.Fatalf("run %d: delete = %v, want a refusal that names the environment", i, deleted)
		}
		if created != nil && !errors.Is(created, ErrInvalidEnvironment) {
			t.Fatalf("run %d: create = %v, want a refusal of the missing image", i, created)
		}
		if (created == nil) == (deleted == nil) {
			t.Fatalf("run %d: create = %v, delete = %v, want exactly one to succeed", i, created, deleted)
		}
	}
}
