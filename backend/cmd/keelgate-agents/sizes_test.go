package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

// The saved sizes replace the configured ones, and a missing or broken file leaves them.
func TestSavedSizes(t *testing.T) {
	configured := agents.EnvironmentSizes{Default: agents.EnvironmentSize{CPU: "1", Memory: "1Gi", Disk: "1Gi"}}
	dir := t.TempDir()
	broken := filepath.Join(dir, "broken.json")
	saved := filepath.Join(dir, "platform.json")
	for path, content := range map[string]string{
		broken: `{"environment_sizes":`,
		saved:  `{"environment_sizes":{"default":{"cpu":"2","memory":"2Gi","disk":"5Gi"},"max":{"cpu":"4","memory":"8Gi","disk":"20Gi"}}}`,
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{filepath.Join(dir, "absent.json"), broken} {
		if got := savedSizes(configured, platformsettings.NewFollower(path, nil))(); got != configured {
			t.Errorf("%s: sizes = %+v, want the configured ones", filepath.Base(path), got)
		}
	}
	got := savedSizes(configured, platformsettings.NewFollower(saved, nil))()
	if got.Default.Memory != "2Gi" || got.Max.CPU != "4" {
		t.Errorf("sizes = %+v, want the saved ones", got)
	}
}

// Without a maximum set, what a server can run decides it.
func TestSavedSizesAutomaticMaximum(t *testing.T) {
	path := filepath.Join(t.TempDir(), "platform.json")
	content := `{"environment_sizes":{"default":{"cpu":"2","memory":"2Gi","disk":"5Gi"},"max":{"cpu":"","memory":"8Gi","disk":""}}}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got := savedSizes(agents.EnvironmentSizes{}, platformsettings.NewFollower(path, nil))()
	want := agents.EnvironmentSize{Memory: "8Gi"}
	if got.Max != want {
		t.Errorf("max = %+v, want %+v", got.Max, want)
	}
}
