package agents

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

// The row round-trips, a change needs the version it was made on, and a service an environment names stays.
func TestPostgres_TeamServices(t *testing.T) {
	r, tenant := testEnvironmentRepo(t)
	ctx := context.Background()
	store := NewTeamServiceStore(r.pool)
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM team_services WHERE tenant_id=$1`, tenant) })

	rec := TeamServiceRecord{
		TenantID: tenant, Name: "billing-stub", Digest: digestA, Version: 1, CreatedBy: "u1", UpdatedBy: "u1",
		SealedCredentials: "sealed", RegistryHost: "registry.example.com",
		Spec: TeamServiceSpec{
			Image: "registry.example.com/team/billing:2.1", Description: "d", Usage: "u", Port: 8099, User: "1000:1000",
			Memory: "256Mi", StartSeconds: 30, Volumes: []string{"/data"}, Variables: map[string]string{"A": "b"},
		},
	}
	if err := store.InsertTeamService(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertTeamService(ctx, rec); !errors.Is(err, errServiceNameTaken) {
		t.Errorf("second insert = %v", err)
	}
	got, err := store.GetTeamService(ctx, tenant, "billing-stub")
	if err != nil || got == nil || got.pinned() != rec.pinned() || got.Spec.Variables["A"] != "b" || got.SealedCredentials != "sealed" {
		t.Fatalf("read %+v %v", got, err)
	}
	if other, err := store.GetTeamService(ctx, "other", "billing-stub"); err != nil || other != nil {
		t.Errorf("another tenant reads %+v %v", other, err)
	}

	changed := *got
	changed.Spec.Memory = "512Mi"
	after, err := store.UpdateTeamService(ctx, changed, false)
	if err != nil || after.Version != 2 {
		t.Fatalf("update %+v %v", after, err)
	}
	if _, err = store.UpdateTeamService(ctx, changed, false); !errors.Is(err, errServiceVersion) {
		t.Errorf("stale update = %v", err)
	}
	if err = store.SetServiceDownload(ctx, tenant, "billing-stub", digestA, "no space"); err != nil {
		t.Fatal(err)
	}
	if got, _ = store.GetTeamService(ctx, tenant, "billing-stub"); got.DownloadError != "no space" || got.DownloadFailedAt == nil {
		t.Errorf("download %+v", got)
	}

	env := testEnvironment(t, r, tenant, "web")
	env.Software = []software.Selection{{Name: "custom/billing-stub"}}
	if err = r.UpdateEnvironment(ctx, env); err != nil {
		t.Fatal(err)
	}
	var inUse *serviceInUseError
	if err = store.DeleteTeamService(ctx, tenant, "billing-stub"); !errors.As(err, &inUse) || len(inUse.Environments) != 1 {
		t.Errorf("delete in use = %v", err)
	}
	missing := env
	missing.ID, missing.Slug, missing.Name = uuid.NewString(), "web-2", "web 2"
	missing.Software = []software.Selection{{Name: "custom/gone"}}
	if err = r.CreateEnvironment(ctx, missing); !errors.Is(err, ErrInvalidEnvironment) {
		t.Errorf("an environment with a service that is not there = %v", err)
	}
	env.Software = nil
	if err = r.UpdateEnvironment(ctx, env); err != nil {
		t.Fatal(err)
	}
	if err = store.DeleteTeamService(ctx, tenant, "billing-stub"); err != nil {
		t.Fatal(err)
	}
	if err = store.DeleteTeamService(ctx, tenant, "billing-stub"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete = %v", err)
	}
}
