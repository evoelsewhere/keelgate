package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
)

// Applier stores the InferenceProviders `keelgate apply` sends, through
// /internal/declared/inferenceproviders, and tells the Registry to rebuild.
// InferenceProviders are platform-wide, so the tenant sent is ignored.
type Applier struct {
	store    Store
	registry interface{ Changed() }
}

var _ declarative.Applier = (*Applier)(nil)

// NewApplier returns the Applier for declarative.KindInferenceProviders.
// registry may be nil.
func NewApplier(store Store, registry interface{ Changed() }) *Applier {
	return &Applier{store: store, registry: registry}
}

// Apply validates the spec with the rules of the manifest schema and upserts
// the row. The connector is built by the Registry, which records a build
// failure on the provider's status, so an accepted provider is Ready here.
func (a *Applier) Apply(ctx context.Context, item declarative.Item) (declarative.Result, error) {
	var spec ip.Spec
	if err := json.Unmarshal(item.Spec, &spec); err != nil {
		return declarative.Result{Outcome: declarative.OutcomeInvalid, Message: "spec is not an InferenceProvider spec: " + err.Error()}, nil
	}
	p := ip.InferenceProvider{ObjectMeta: dv1.ObjectMeta{Name: item.Name, Namespace: item.Namespace}, Spec: spec}
	if err := p.Validate(); err != nil {
		return declarative.Result{Outcome: declarative.OutcomeInvalid, Message: err.Error()}, nil
	}
	changed, err := a.store.Upsert(ctx, Stored{Provider: p, UID: item.UID, Generation: item.Generation, Repository: item.Repository})
	if errors.Is(err, ErrHeldByConsole) {
		return declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: err.Error() + "; delete it there or use another name"}, nil
	}
	if err != nil {
		return declarative.Result{}, fmt.Errorf("apply InferenceProvider %s: %w", item.Name, err)
	}
	if changed && a.registry != nil {
		a.registry.Changed()
	}
	return declarative.Result{Outcome: declarative.OutcomeProjected, ID: p.ProviderName(), Ready: true}, nil
}

// Delete removes the declared provider. A missing one is success.
func (a *Applier) Delete(ctx context.Context, _, name string) error {
	existed, err := a.store.Delete(ctx, name)
	if err != nil {
		return err
	}
	if existed && a.registry != nil {
		a.registry.Changed()
	}
	return nil
}

// List returns every declared provider. A prune deletes only what it lists,
// so a provider made in the console is never pruned.
func (a *Applier) List(ctx context.Context, _ string) ([]declarative.Declared, error) {
	stored, err := a.store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]declarative.Declared, 0, len(stored))
	for _, s := range stored {
		if s.fromConsole() {
			continue
		}
		out = append(out, declarative.Declared{Name: s.Provider.Name, UID: s.UID})
	}
	return out, nil
}
