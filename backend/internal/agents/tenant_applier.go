package agents

import (
	"context"
	"errors"
	"fmt"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// tenantRuntime is what the applier asks of the container runtime.
type tenantRuntime interface {
	EnsureTenant(ctx context.Context, tenantID string) error
	RemoveTenant(ctx context.Context, tenantID string) error
	Tenants(ctx context.Context) ([]string, error)
}

// TenantApplier serves declarative.KindTenants. An apply makes sure the tenant's network exists and a delete removes it
// (docs/adr/2026-12-15-docker-runtime.md, Decision 4). The tenant record itself is the registry file the config command
// writes.
type TenantApplier struct {
	runtime tenantRuntime
}

var _ declarative.Applier = (*TenantApplier)(nil)

// NewTenantApplier returns the Applier for declarative.KindTenants.
func NewTenantApplier(runtime tenantRuntime) *TenantApplier { return &TenantApplier{runtime: runtime} }

// Apply makes the tenant's network ready and starts filling its pool.
func (a *TenantApplier) Apply(ctx context.Context, item declarative.Item) (declarative.Result, error) {
	err := a.runtime.EnsureTenant(ctx, item.TenantID)
	if errors.Is(err, dockerruntime.ErrNoSubnet) {
		return declarative.Result{Outcome: declarative.OutcomePending, Message: err.Error()}, nil
	}
	if err != nil {
		return declarative.Result{}, fmt.Errorf("ensure tenant runtime: %w", err)
	}
	return declarative.Result{Outcome: declarative.OutcomeProjected, ID: item.TenantID, Ready: true}, nil
}

// Delete removes the tenant's pool and network. A tenant whose agents still run is in use.
func (a *TenantApplier) Delete(ctx context.Context, tenantID, _ string) error {
	err := a.runtime.RemoveTenant(ctx, tenantID)
	if errors.Is(err, dockerruntime.ErrTenantBusy) {
		return fmt.Errorf("%w: %w", declarative.ErrInUse, err)
	}
	return err
}

// List returns every tenant that has a network. The kind is platform-wide, so tenantID is the platform tenant.
func (a *TenantApplier) List(ctx context.Context, _ string) ([]declarative.Declared, error) {
	tenants, err := a.runtime.Tenants(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]declarative.Declared, 0, len(tenants))
	for _, t := range tenants {
		out = append(out, declarative.Declared{Name: t})
	}
	return out, nil
}
