package main

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

// The image installs this file as Claude Code's managed settings. Its hook keys
// keep every hook but the platform's own from running in the session-manager
// container, and that one is declared for each supported event.
func TestClaudeManagedSettings_Hooks(t *testing.T) {
	data, err := os.ReadFile("agent-clis/claude-managed-settings.json")
	if err != nil {
		t.Fatal(err)
	}
	type hook struct {
		Type    string   `json:"type"`
		Command string   `json:"command"`
		Args    []string `json:"args"`
		Timeout int      `json:"timeout"`
	}
	var got struct {
		AllowManagedHooksOnly *bool     `json:"allowManagedHooksOnly"`
		DisableAllHooks       *bool     `json:"disableAllHooks"`
		AllowedHTTPHookURLs   *[]string `json:"allowedHttpHookUrls"`
		Hooks                 map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []hook `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.AllowManagedHooksOnly == nil || !*got.AllowManagedHooksOnly {
		t.Error("allowManagedHooksOnly is not true")
	}
	if got.DisableAllHooks == nil || *got.DisableAllHooks {
		t.Error("disableAllHooks is not false")
	}
	if got.AllowedHTTPHookURLs == nil || len(*got.AllowedHTTPHookURLs) != 0 {
		t.Errorf("allowedHttpHookUrls = %v, want []", got.AllowedHTTPHookURLs)
	}
	want := slices.Sorted(slices.Values(harnesses.ClaudeHookEvents))
	if events := slices.Sorted(maps.Keys(got.Hooks)); !slices.Equal(events, want) {
		t.Errorf("events = %v, want harnesses.ClaudeHookEvents %v", events, want)
	}
	for event, matchers := range got.Hooks {
		if len(matchers) != 1 || matchers[0].Matcher != "" || len(matchers[0].Hooks) != 1 {
			t.Errorf("%s: %+v, want one hook for everything", event, matchers)
			continue
		}
		// The relay gives up after 1200 seconds, so it answers before this.
		h := matchers[0].Hooks[0]
		if h.Type != "command" || h.Command != "/usr/local/bin/keelgate-shell" || !slices.Equal(h.Args, []string{"plugin-hook"}) || h.Timeout <= 1200 {
			t.Errorf("%s runs %+v", event, h)
		}
	}
}
