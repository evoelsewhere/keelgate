package platformsettings_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

func readYAML(t *testing.T, path ...string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(append([]string{"..", "..", ".."}, path...)...))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	if err := yaml.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func at(t *testing.T, m map[string]any, path ...string) any {
	t.Helper()
	var v any = m
	for _, key := range path {
		section, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = section[key]
	}
	return v
}

// The bundle's rendered files set none of the values: one there would be the operator's, and read-only in the console.
func TestBundleSetsNoPlatformSetting(t *testing.T) {
	for _, tc := range []struct {
		file string
		path []string
	}{
		{"internal.platform.brand.yaml", []string{"productName"}},
		{"cmd.keelgate-events.yaml", []string{"retention", "defaultDays"}},
		{"cmd.keelgate-agents.yaml", []string{"agents", "environments"}},
		{"cmd.keelgate-agents.yaml", []string{"runRecords"}},
	} {
		if v := at(t, readYAML(t, "..", "deploy", "compose", "config", tc.file), tc.path...); v != nil {
			t.Errorf("%s sets %v to %v", tc.file, tc.path, v)
		}
	}
}

// The defaults the console shows are the ones the services start with.
func TestDefaultsAgreeWithTheServices(t *testing.T) {
	name := at(t, readYAML(t, "internal", "platform", "brand", "config", "base.yaml"), "productName")
	if name != brand.DefaultProductName {
		t.Errorf("brand base.yaml productName = %v, want %q", name, brand.DefaultProductName)
	}
	days := at(t, readYAML(t, "cmd", "keelgate-events", "config", "base.yaml"), "retention", "defaultDays")
	if days != float64(platformsettings.DefaultRetentionDays) {
		t.Errorf("keelgate-events base.yaml retention.defaultDays = %v, want %d", days, platformsettings.DefaultRetentionDays)
	}
	environments := readYAML(t, "cmd", "keelgate-agents", "config", "base.yaml")
	if v := at(t, environments, "runRecords"); v != nil {
		t.Errorf("keelgate-agents base.yaml runRecords = %v, want none: a value there would win over the console", v)
	}
	sizes := platformsettings.DefaultSizes()
	for key, want := range map[string]platformsettings.Size{"defaultSize": sizes.Default, "maxSize": sizes.Max} {
		data, err := json.Marshal(at(t, environments, "agents", "environments", key))
		if err != nil {
			t.Fatal(err)
		}
		var got platformsettings.Size
		if err := json.Unmarshal(data, &got); err != nil || got != want {
			t.Errorf("keelgate-agents base.yaml %s = %+v, %v, want %+v", key, got, err, want)
		}
	}
}

// The product name has the bounds of the theme contract.
func TestProductNameBoundsAgreeWithTheTheme(t *testing.T) {
	bounds, ok := at(t, readYAML(t, "..", "frontend", "src", "packages", "hades", "manifest.json"), "productName").(map[string]any)
	if !ok || bounds["maxLength"] != float64(platformsettings.MaxProductNameRunes) || bounds["pattern"] != `^[\p{L}\p{N} .\-&']+$` {
		t.Errorf("theme productName bounds = %v", bounds)
	}
}
