package agents

import (
	"context"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// authoringSwitch reports whether a tenant accepts API writes.
type authoringSwitch interface {
	APIAuthoringEnabled(tenantID string) bool
}

type declaredWriteKey struct{}

// declaredWrite is a write an Applier makes for a resource `keelgate apply` sent. It has no caller.
type declaredWrite struct {
	tenantID    string
	createdBy   string
	resourceUID string
	generation  int64
	repository  string
	// terms are those of an import from a repository, nil for an item of `keelgate apply`.
	terms *declarative.ImportTerms
}

// withDeclaredWrite marks ctx as a declared write. The service skips the caller checks, takes the
// tenant from the item and records the resource's UID, generation and repository on the row.
// created_by names the resource. The repository annotation is tenant-writable, so it is shown,
// never attributed.
func withDeclaredWrite(ctx context.Context, item declarative.Item) context.Context {
	return context.WithValue(observability.WithTenant(ctx, item.TenantID), declaredWriteKey{}, declaredWrite{
		tenantID:    item.TenantID,
		createdBy:   "resource:" + item.Namespace + "/" + item.Name,
		resourceUID: item.UID,
		generation:  item.Generation,
		repository:  item.Repository,
		terms:       item.Import,
	})
}

func declaredFromContext(ctx context.Context) (declaredWrite, bool) {
	d, ok := ctx.Value(declaredWriteKey{}).(declaredWrite)
	return d, ok
}

// refuseAPIWrite refuses an API write in a locked tenant, or to an item a resource owns.
// A declared write passes.
func refuseAPIWrite(ctx context.Context, sw authoringSwitch, tenantID, source string) error {
	if _, ok := declaredFromContext(ctx); ok {
		return nil
	}
	if !sw.APIAuthoringEnabled(tenantID) {
		return declarative.ErrAPIAuthoringDisabled
	}
	if source == declarative.SourceDeclared {
		return declarative.ErrManagedByResource
	}
	return nil
}

// sourceFor is the source, resource UID, resource generation and repository a new row takes.
func sourceFor(ctx context.Context) (string, string, int64, string) {
	if d, ok := declaredFromContext(ctx); ok {
		return declarative.SourceDeclared, d.resourceUID, d.generation, d.repository
	}
	return declarative.SourceAPI, "", 0, ""
}
