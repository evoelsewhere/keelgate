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
	srv := NewServer(Backends{Agents: backend.URL, Inference: backend.URL, Triggers: backend.URL, Skills: backend.URL, Identity: backend.URL, Authorizer: backend.URL, Policy: backend.URL}, keelgatejson.NewClient(logging.NewLogger()), testBrand)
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
		{"agents.imports.branches", map[string]any{"connection": "gh", "repository": "acme/agents"}, []string{"GET", "/api/v1/repository-imports/branches?connection=gh&repository=acme%2Fagents", "null"}},
		{"agents.imports.preview", map[string]any{"connection": "gh", "repository": "acme/agents"}, []string{"POST", "/api/v1/repository-imports/preview", `{"connection":"gh","repository":"acme/agents"}`}},
		{"agents.imports.create", map[string]any{"connection": "gh", "repository": "acme/agents", "commit": "abc", "follow": true, "take_over": []any{"agents/po"}}, []string{"POST", "/api/v1/repository-imports", `{"commit":"abc","connection":"gh","follow":true,"repository":"acme/agents","take_over":["agents/po"]}`}},
		{"agents.imports.sync", map[string]any{"id": "imp-1", "take_over": []any{"agents/qa"}}, []string{"POST", "/api/v1/repository-imports/imp-1/apply", `{"take_over":["agents/qa"]}`}},
		{"agents.imports.follow", map[string]any{"id": "imp-1", "follow": false}, []string{"PATCH", "/api/v1/repository-imports/imp-1", `{"follow":false}`}},
		{"agents.imports.activity", map[string]any{"id": "imp-1"}, []string{"GET", "/api/v1/repository-imports/imp-1/activity", "null"}},
		{"factories.create", map[string]any{"name": "Support"}, []string{"POST", "/api/v1/factories", `{"name":"Support"}`}},
		{"factories.update", map[string]any{"id": "f-1", "name": "Desk"}, []string{"PATCH", "/api/v1/factories/f-1", `{"description":null,"name":"Desk"}`}},
		{"factories.activity", map[string]any{"id": "general"}, []string{"GET", "/api/v1/factories/general/activity", "null"}},
		{"factories.files", map[string]any{"id": "f-1", "folder": "ops", "for_repository": true}, []string{"GET", "/api/v1/factories/f-1/export?folder=ops&for=repository", "null"}},
		{"factories.export", map[string]any{"id": "f-1", "connection": "gh", "repository": "acme/shop", "branch": "main"}, []string{"POST", "/api/v1/factories/f-1/export", `{"branch":"main","connection":"gh","folder":"","repository":"acme/shop"}`}},
		{"factories.propose_change", map[string]any{"id": "f-1", "kind": "agents", "item_id": "at-1", "change": map[string]any{"name": "X"}}, []string{"POST", "/api/v1/factories/f-1/proposals", `{"change":{"name":"X"},"item_id":"at-1","kind":"agents","on_top":false,"title":""}`}},
		{"factories.cancel_export", map[string]any{"id": "f-1"}, []string{"DELETE", "/api/v1/factories/f-1/export", "null"}},
		{"factories.limit", map[string]any{"id": "f-1"}, []string{"GET", "/api/v1/factories/f-1/limit", "null"}},
		{"factories.set_limit", map[string]any{"id": "f-1", "models": []any{"a/*"}, "skills": []any{}}, []string{"PUT", "/api/v1/factories/f-1/limit", `{"limit":{"connections":null,"hosts":null,"internet":"","models":["a/*"],"monthly_usd":0,"skills":[],"tools":null},"stop_agents":false}`}},
		{"factories.set_limit", map[string]any{"id": "f-1", "remove": true}, []string{"PUT", "/api/v1/factories/f-1/limit", `{"limit":null,"stop_agents":false}`}},
		{"factories.people", map[string]any{"id": "f-1"}, []string{"GET", "/api/v1/policy/factories/f-1/people", "null"}},
		{"factories.set_role", map[string]any{"id": "f-1", "principal_id": "u-1", "role": "viewer"}, []string{"PUT", "/api/v1/policy/factories/f-1/people/u-1", `{"role":"viewer"}`}},
		{"factories.remove_role", map[string]any{"id": "f-1", "principal_id": "u-1"}, []string{"DELETE", "/api/v1/policy/factories/f-1/people/u-1", "null"}},
		{"factories.delete", map[string]any{"id": "f-1"}, []string{"DELETE", "/api/v1/factories/f-1", "null"}},
		{"factories.delete", map[string]any{"id": "f-1", "agents_to_general": true}, []string{"DELETE", "/api/v1/factories/f-1?agents=general", "null"}},
		{"agents.imports.disconnect", map[string]any{"id": "imp-1"}, []string{"DELETE", "/api/v1/repository-imports/imp-1", "null"}},
		{"triggers.routing.preview", map[string]any{"routing": routing, "text": "help"}, []string{"POST", "/api/v1/triggers/routing/preview", `{"routing":{"candidates":["at-1"],"model":"liquid/d1"},"text":"help"}`}},
		{"platform.settings.set", map[string]any{"key": "product_name", "value": "Acme", "version": 3}, []string{"PUT", "/api/v1/identity/platform-settings/product_name", `{"value":"Acme","version":3}`}},
		{"triggers.fire", map[string]any{"id": "tr-1", "variables": map[string]any{"env": "prod"}}, []string{"POST", "/api/v1/trigger-fires/tr-1", `{"variables":{"env":"prod"}}`}},
		{"triggers.deliveries.list", map[string]any{"trigger_ids": []any{"tr-1", "tr-2"}}, []string{"GET", "/api/v1/trigger-deliveries?trigger_id=tr-1&trigger_id=tr-2", "null"}},
		{"triggers.deliveries.list", map[string]any{"trigger_id": "tr-1", "status": "failed", "kind": "manual"}, []string{"GET", "/api/v1/trigger-deliveries?kind=manual&status=failed&trigger_id=tr-1", "null"}},
		{"runs.list", map[string]any{"q": "fix", "trigger_kind": "none", "created_by": "me"}, []string{"GET", "/api/v1/runs?created_by=me&q=fix&trigger_kind=none", "null"}},
		{"runs.start", map[string]any{"agent_type_id": "at-1", "model_id": "m", "reasoning_effort": "high"}, []string{"POST", "/api/v1/runs", `{"agent_type_id":"at-1","model_id":"m","reasoning_effort":"high"}`}},
		{"catalogs.skills.get", map[string]any{"marketplace": "team", "path": "skills/triage"}, []string{"GET", "/v1/marketplaces/team/skills/skills%2Ftriage", "null"}},
		{"catalogs.plugins.set_options", map[string]any{"source": "acme", "name": "kit", "values": map[string]any{"site": nil}}, []string{"PUT", "/v1/plugins/acme/kit/options", `{"values":{"site":null}}`}},
		{"graders.replace", map[string]any{"agent_type_id": "at-1", "name": "g", "revision": 2, "description": "d", "model": "m", "questions": []any{}}, []string{"PUT", "/api/v1/agent-types/at-1/graders/g", `{"agent_type_id":"at-1","description":"d","model":"m","name":"g","questions":[],"revision":2}`}},
		{"runs.configuration", map[string]any{"run_id": "run-1"}, []string{"GET", "/api/v1/runs/run-1/configuration", "null"}},
		{"agents.versions.list", map[string]any{"agent_type_id": "at-1"}, []string{"GET", "/api/v1/agent-types/at-1/configurations", "null"}},
		{"agents.versions.restore", map[string]any{"agent_type_id": "at-1", "digest": "abc"}, []string{"POST", "/api/v1/agent-types/at-1/configurations/abc/restore", "null"}},
		{"runs.memories", map[string]any{"run_id": "run-1"}, []string{"GET", "/api/v1/runs/run-1/memories", "null"}},
		{"memories.list", map[string]any{"repository": "acme/shop"}, []string{"GET", "/api/v1/memories?repository=acme%2Fshop", "null"}},
		{"memories.repositories", map[string]any{}, []string{"GET", "/api/v1/memories/repositories", "null"}},
		{"memories.waiting", map[string]any{}, []string{"GET", "/api/v1/memories/waiting", "null"}},
		{"memories.create", map[string]any{"agent_type_id": "at-1", "text": "Lint first."}, []string{"POST", "/api/v1/memories", `{"agent_type_id":"at-1","text":"Lint first."}`}},
		{"memories.change", map[string]any{"id": "mem-1", "version": 2, "decision": "accept"}, []string{"PATCH", "/api/v1/memories/mem-1", `{"decision":"accept","id":"mem-1","version":2}`}},
		{"memories.dreams.get", map[string]any{}, []string{"GET", "/api/v1/memories/dreams", "null"}},
		{"memories.dreams.set", map[string]any{"enabled": true, "model": "m/a", "hour": 18, "limit_usd": 1}, []string{"PUT", "/api/v1/memories/dreams", `{"enabled":true,"hour":18,"limit_usd":1,"model":"m/a"}`}},
		{"evals.get", map[string]any{"agent_type_id": "at-1"}, []string{"GET", "/api/v1/agent-types/at-1/evals", "null"}},
		{"evals.cases.create", map[string]any{"agent_type_id": "at-1", "name": "n", "message": "m", "check_command": "true"}, []string{"POST", "/api/v1/agent-types/at-1/evals/cases", `{"agent_type_id":"at-1","check_command":"true","message":"m","name":"n"}`}},
		{"evals.cases.replace", map[string]any{"id": "case-1", "revision": 2, "name": "n", "message": "m", "check_command": "true"}, []string{"PUT", "/api/v1/eval-cases/case-1", `{"check_command":"true","id":"case-1","message":"m","name":"n","revision":2}`}},
		{"evals.cases.replace", map[string]any{"id": "case-1", "revision": 2, "updated_at": "2026-12-28T01:02:03.456789Z", "name": "n", "message": "m", "check_command": "true"}, []string{"PUT", "/api/v1/eval-cases/case-1", `{"check_command":"true","id":"case-1","message":"m","name":"n","revision":2,"updated_at":"2026-12-28T01:02:03.456789Z"}`}},
		{"evals.cases.prepare", map[string]any{"id": "case-1"}, []string{"POST", "/api/v1/eval-cases/case-1/prepare", "null"}},
		{"evals.cases.remove", map[string]any{"id": "case-1"}, []string{"DELETE", "/api/v1/eval-cases/case-1", "null"}},
		{"evals.trials.start", map[string]any{"agent_type_id": "at-1", "digest": "abc"}, []string{"POST", "/api/v1/agent-types/at-1/evals/trials", `{"agent_type_id":"at-1","digest":"abc"}`}},
		{"evals.trials.get", map[string]any{"id": "trial-1"}, []string{"GET", "/api/v1/eval-trials/trial-1", "null"}},
		{"evals.trials.stop", map[string]any{"id": "trial-1"}, []string{"POST", "/api/v1/eval-trials/trial-1/stop", "null"}},
		{"evals.set_gate", map[string]any{"agent_type_id": "at-1", "gate": "hold"}, []string{"PUT", "/api/v1/agent-types/at-1/evals/gate", `{"agent_type_id":"at-1","gate":"hold"}`}},
		{"models.pricing.set_override", map[string]any{"provider": "bedrock", "model_id": "m", "input_cost_per_1m": nil, "output_cost_per_1m": 15}, []string{"PUT", "/v1/catalog/pricing/bedrock/m/override", `{"input_cost_per_1m":null,"output_cost_per_1m":15}`}},
		{"policy.explain", map[string]any{"principal_type": "AGENT", "principal_id": "a"}, []string{"GET", "/v1/policy/scopes/explain?principal_id=a&principal_type=AGENT", "null"}},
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

// An empty value in a path would name the list or another route, so a delete could reach more than it was asked to.
func TestForwardedTools_RefuseAnEmptyPathValue(t *testing.T) {
	last, call := answeringTools(t, `{}`)
	for tool, args := range map[string]map[string]any{
		"mcp_servers.delete":       {"name": ""},
		"platform.settings.reset":  {"key": ""},
		"catalogs.sources.delete":  {"source": ""},
		"analytics.principals.get": {"principal_id": ""},
		"triggers.deliveries.get":  {"id": ""},
		"graders.delete":           {"agent_type_id": "at-1", "name": ""},
		"agents.versions.restore":  {"agent_type_id": "at-1", "digest": ""},
		"memories.change":          {"id": "", "version": 1},
		"evals.cases.remove":       {"id": ""},
		"evals.trials.stop":        {"id": ""},
		"catalogs.plugins.file":    {"source": "acme", "name": "kit", "path": ""},
	} {
		if text := call(tool, args); len(*last) != 0 || !strings.Contains(text, "is required") {
			t.Errorf("%s with %v sent %v and answered %q", tool, args, *last, text)
		}
		*last = nil
	}
}
