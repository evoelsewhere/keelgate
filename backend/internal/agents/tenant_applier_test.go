package agents

import (
	"context"
	"errors"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

type fakeTenantRuntime struct {
	ensured   []string
	ensureErr error
	removeErr error
}

func (f *fakeTenantRuntime) EnsureTenant(_ context.Context, id string) error {
	f.ensured = append(f.ensured, id)
	return f.ensureErr
}
func (f *fakeTenantRuntime) RemoveTenant(context.Context, string) error { return f.removeErr }
func (f *fakeTenantRuntime) Tenants(context.Context) ([]string, error)  { return []string{"acme"}, nil }

func TestTenantApplier(t *testing.T) {
	ctx := context.Background()
	rt := &fakeTenantRuntime{}
	a := NewTenantApplier(rt)
	res, err := a.Apply(ctx, declarative.Item{TenantID: "acme", Name: "acme"})
	if err != nil || res.Outcome != declarative.OutcomeProjected || !res.Ready || len(rt.ensured) != 1 {
		t.Fatalf("Apply = %+v, %v; ensured %v", res, err, rt.ensured)
	}
	rt.ensureErr = dockerruntime.ErrNoSubnet
	if res, err = a.Apply(ctx, declarative.Item{TenantID: "b", Name: "b"}); err != nil || res.Outcome != declarative.OutcomePending {
		t.Errorf("Apply with no subnet left = %+v, %v; want Pending", res, err)
	}
	rt.removeErr = dockerruntime.ErrTenantBusy
	if err = a.Delete(ctx, "acme", "acme"); !errors.Is(err, declarative.ErrInUse) {
		t.Errorf("Delete of a busy tenant = %v, want ErrInUse", err)
	}
	if items, err := a.List(ctx, declarative.PlatformTenant); err != nil || len(items) != 1 || items[0].Name != "acme" {
		t.Errorf("List = %+v, %v", items, err)
	}
}
