package keelgatemcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mcpkit "github.com/evoelsewhere/keelgate/backend/internal/platform/mcp"
)

// answeringTools serves the tools over one API that records the last request and answers with body.
func answeringTools(t *testing.T, body string) (*[]string, func(tool string, args map[string]any) string) {
	t.Helper()
	last := &[]string{}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sent any
		_ = json.NewDecoder(r.Body).Decode(&sent)
		b, _ := json.Marshal(sent)
		*last = []string{r.Method, r.URL.RequestURI(), string(b)}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(backend.Close)
	srv := NewServer(Backends{Agents: backend.URL, Triggers: backend.URL, Skills: backend.URL}, keelgatejson.NewClient(logging.NewLogger()), testBrand)
	gw := httptest.NewServer(mcpkit.NewController("/mcp", srv).Handler())
	t.Cleanup(gw.Close)
	call := mcpCaller(t, gw.URL)
	call("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "t", "version": "0"}})
	return last, func(tool string, args map[string]any) string {
		result, _ := call("tools/call", map[string]any{"name": tool, "arguments": args})["result"].(map[string]any)
		content := asSlice(result["content"])
		if len(content) == 0 {
			t.Fatalf("%s returned no content", tool)
		}
		text, _ := content[0].(map[string]any)["text"].(string)
		return text
	}
}

func TestNewToolsForwardMethodPathAndBody(t *testing.T) {
	last, call := answeringTools(t, `{}`)
	skill := map[string]any{"marketplace": "team", "path": "skills/triage"}
	plugin := map[string]any{"source": "acme", "name": "kit"}
	routing := map[string]any{"candidates": []any{"at-1"}, "model": "liquid/d1"}
	for _, tc := range []struct {
		tool string
		args map[string]any
		want []string
	}{
		{"catalogs.skills.list", map[string]any{"search": "a b", "marketplace": "team", "limit": 5, "offset": 10}, []string{"GET", "/v1/marketplaces/skills?limit=5&marketplace=team&offset=10&search=a+b", "null"}},
		{"catalogs.plugins.list", map[string]any{"source": "acme"}, []string{"GET", "/v1/plugins?source=acme", "null"}},
		{"catalogs.plugins.get", plugin, []string{"GET", "/v1/plugins/acme/kit", "null"}},
		{"catalogs.bundles.list", map[string]any{}, []string{"GET", "/v1/bundles", "null"}},
		{"catalogs.bundles.get", map[string]any{"slug": "ops"}, []string{"GET", "/v1/bundles/ops", "null"}},
		{"catalogs.bundles.create", map[string]any{"slug": "ops", "name": "Ops", "skills": []any{skill}, "plugins": []any{plugin}}, []string{"POST", "/v1/bundles", `{"name":"Ops","plugins":[{"name":"kit","source":"acme"}],"skills":[{"marketplace":"team","path":"skills/triage"}],"slug":"ops"}`}},
		{"catalogs.bundles.update", map[string]any{"slug": "ops", "skills": []any{}, "add_plugins": []any{plugin}}, []string{"PATCH", "/v1/bundles/ops", `{"add_plugins":[{"name":"kit","source":"acme"}],"skills":[]}`}},
		{"catalogs.bundles.delete", map[string]any{"slug": "ops"}, []string{"DELETE", "/v1/bundles/ops", "null"}},
		{"agents.environments.suggest", map[string]any{"repository": "acme/shop", "folder": "api"}, []string{"POST", "/api/v1/environment-suggestions", `{"folder":"api","repository":"acme/shop"}`}},
		{"agents.environments.setup", map[string]any{"id": "env-1"}, []string{"GET", "/api/v1/environments/env-1/setup", "null"}},
		{"triggers.routing.preview", map[string]any{"routing": routing, "text": "help"}, []string{"POST", "/api/v1/triggers/routing/preview", `{"routing":{"candidates":["at-1"],"model":"liquid/d1"},"text":"help"}`}},
		{"agents.update", map[string]any{"agent_type_id": "at-1", "bundles": []any{}, "repository_content": false}, []string{"PATCH", "/api/v1/agent-types/at-1", `{"agent_type_id":"at-1","bundles":[],"repository_content":false}`}},
	} {
		*last = nil
		if text := call(tc.tool, tc.args); !reflect.DeepEqual(*last, tc.want) {
			t.Errorf("%s sent %v, want %v (%s)", tc.tool, *last, tc.want, text)
		}
	}
}

// A replace clears what it leaves out, so a tool that could not name a field would lose it.
func TestEnvironmentsReplace_SendsEveryField(t *testing.T) {
	last, call := answeringTools(t, `{}`)
	call("agents.environments.replace", map[string]any{
		"id": "env-1", "name": "Shop", "setup_script": "npm ci",
		"software":  []any{map[string]any{"name": "postgresql", "version": "18", "memory": "1Gi"}},
		"variables": []any{map[string]any{"name": "LOG_LEVEL", "value": "debug"}},
	})
	want := []string{"PUT", "/api/v1/environments/env-1", `{"name":"Shop","setup_script":"npm ci","software":[{"memory":"1Gi","name":"postgresql","version":"18"}],"variables":[{"name":"LOG_LEVEL","value":"debug"}]}`}
	if !reflect.DeepEqual(*last, want) {
		t.Errorf("sent %v, want %v", *last, want)
	}
}

func TestEnvironmentsSoftware_FitsAResponseAndGivesOneInFull(t *testing.T) {
	entries := make([]map[string]any, 100)
	for i := range entries {
		entries[i] = map[string]any{
			"name": fmt.Sprintf("tool-%d", i), "label": "Tool", "group": "Languages", "kind": "tool", "enabled": true,
			"default_version": "2", "versions": []any{map[string]any{"version": "2", "download_mb": 9}, map[string]any{"version": "1"}},
			"memory_bytes": 0, "usage": strings.Repeat("How to use it. ", 60),
		}
	}
	catalog, err := json.Marshal(map[string]any{"software": entries, "templates": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	_, call := answeringTools(t, string(catalog))

	list := call("agents.environments.software", map[string]any{})
	var got struct {
		Software []struct {
			Name     string   `json:"name"`
			Versions []string `json:"versions"`
		} `json:"software"`
	}
	if err := json.Unmarshal([]byte(list), &got); err != nil {
		t.Fatalf("the list is not JSON: %v", err)
	}
	if len(got.Software) != 100 || !reflect.DeepEqual(got.Software[0].Versions, []string{"2", "1"}) || strings.Contains(list, "usage") {
		t.Errorf("list = %.300s", list)
	}
	if one := call("agents.environments.software", map[string]any{"name": "tool-7"}); !strings.Contains(one, "How to use it") || strings.Contains(one, "tool-8") {
		t.Errorf("one entry = %.300s", one)
	}
	if none := call("agents.environments.software", map[string]any{"name": "nope"}); !strings.Contains(none, `no software "nope"`) {
		t.Errorf("an unknown name answered %.300s", none)
	}
}

func TestPluginsGet_LeavesOutTheLongTexts(t *testing.T) {
	_, call := answeringTools(t, `{"name":"kit","readme":"long","manifest":"long","files":[1],"omitted":[],"options":[]}`)
	if got := call("catalogs.plugins.get", map[string]any{"source": "acme", "name": "kit"}); got != `{"name":"kit","options":[]}` {
		t.Errorf("plugin = %s", got)
	}
}
