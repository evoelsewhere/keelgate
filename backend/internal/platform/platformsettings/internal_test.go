package platformsettings

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// A Follower reads a change after a few seconds and keeps the last good values while the file is missing or broken.
func TestFollower(t *testing.T) {
	path := filepath.Join(t.TempDir(), "platform.json")
	now := time.Unix(1000, 0)
	f := NewFollower(path, nil)
	f.now = func() time.Time { return now }
	write := func(content string) {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		now = now.Add(statEvery)
	}
	if got := f.Values(); !reflect.DeepEqual(got, Values{}) {
		t.Errorf("values without a file = %+v", got)
	}
	write(`{"product_name":"Acme"}`)
	if got := f.Values().ProductName; got != "Acme" {
		t.Errorf("name = %q, want Acme", got)
	}
	if err := os.WriteFile(path, []byte(`{"product_name":"Too soon"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := f.Values().ProductName; got != "Acme" {
		t.Errorf("name before the next look = %q, want Acme", got)
	}
	for _, broken := range []string{`{`, `{"product_name":"a\nb"}`, `{"event_retention_days":-1}`} {
		write(broken)
		if got := f.Values().ProductName; got != "Acme" {
			t.Errorf("name with %q = %q, want the last good one", broken, got)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	now = now.Add(statEvery)
	if got := f.Values().ProductName; got != "Acme" {
		t.Errorf("name without the file = %q, want the last good one", got)
	}
	write(`{}`)
	if got := f.Values(); !reflect.DeepEqual(got, Values{}) {
		t.Errorf("values after a return to the defaults = %+v", got)
	}
}

// Only what a rendered file sets is the operator's, and a part of the sizes keeps the defaults for the rest.
func TestOperatorValues(t *testing.T) {
	files := map[string]map[string]any{}
	overlay := func(module string) (map[string]any, error) { return files[module], nil }
	got, err := operatorValues(overlay)
	if err != nil || !reflect.DeepEqual(got, Values{}) {
		t.Fatalf("values without files = %+v, %v", got, err)
	}
	files[agentsModule] = map[string]any{"runRecords": map[string]any{"keptDays": 0}}
	if got, err = operatorValues(overlay); err != nil || got.RunRecordDays == nil || *got.RunRecordDays != 0 {
		t.Errorf("run record days of a file with 0 = %+v, %v, want 0 as a value of the file", got.RunRecordDays, err)
	}
	files[brandModule] = map[string]any{"productName": "Acme"}
	files[eventsModule] = map[string]any{"retention": map[string]any{"defaultDays": 7}}
	files[agentsModule] = map[string]any{"agents": map[string]any{"environments": map[string]any{
		"maxSize": map[string]any{"cpu": "8", "memory": "16Gi", "disk": "50Gi"},
	}}}
	got, err = operatorValues(overlay)
	if err != nil || got.ProductName != "Acme" || got.EventRetentionDays != 7 || got.EnvironmentSizes == nil ||
		got.EnvironmentSizes.Default != DefaultSizes().Default || got.EnvironmentSizes.Max.CPU != "8" {
		t.Errorf("values = %+v, %v", got, err)
	}
}
