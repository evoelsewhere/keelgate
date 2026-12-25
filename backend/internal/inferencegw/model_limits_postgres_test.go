package inferencegw

import (
	"slices"
	"testing"
)

func TestPostgres_ChangeProviderModelKeepsWhatItLeavesOut(t *testing.T) {
	repo, pool, family := testCatalogRepo(t)
	ctx := t.Context()
	t.Cleanup(func() {
		_, _ = pool.Exec(t.Context(), `DELETE FROM provider_model_overrides WHERE model_id = $1`, family)
	})
	number := func(n int64) LimitChange { return LimitChange{Set: true, Value: &n} }
	off := false
	for _, step := range []struct {
		name    string
		change  ProviderModelChange
		enabled bool
		limits  ModelLimits
	}{
		{"a limit alone leaves the model on", ProviderModelChange{ContextWindow: number(9000)}, true, ModelLimits{9000, 0}},
		{"off keeps the limit", ProviderModelChange{Enabled: &off}, false, ModelLimits{9000, 0}},
		{"the other limit keeps both", ProviderModelChange{MaxOutputTokens: number(80)}, false, ModelLimits{9000, 80}},
		{"null clears one", ProviderModelChange{ContextWindow: LimitChange{Set: true}}, false, ModelLimits{0, 80}},
	} {
		if err := repo.ChangeProviderModel(ctx, "compatible:t", family, step.change); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		all, err := repo.ListProviderModelOverrides(ctx)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(all, func(o ProviderModelOverride) bool { return o.ModelID == family })
		if i < 0 || all[i].Enabled != step.enabled || all[i].Limits != step.limits {
			t.Errorf("%s: %+v", step.name, all)
		}
		snap, err := repo.LoadSnapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := snap.limitsOf("compatible:t", family, nil); got != step.limits || snap.isRouteDisabled("compatible:t", family) == step.enabled {
			t.Errorf("%s: snapshot has %+v", step.name, got)
		}
	}
}
