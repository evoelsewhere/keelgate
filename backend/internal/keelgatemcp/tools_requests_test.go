package keelgatemcp

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mcpkit "github.com/evoelsewhere/keelgate/backend/internal/platform/mcp"
)

// toolRequest is what the last tool call sent to the APIs.
type toolRequest struct {
	query string
	body  map[string]any
}

// recordingTools serves the tools over APIs that record each request.
func recordingTools(t *testing.T) (*toolRequest, func(method string, params any) map[string]any) {
	t.Helper()
	last := &toolRequest{}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last.query, last.body = r.URL.RawQuery, nil
		_ = json.NewDecoder(r.Body).Decode(&last.body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(backend.Close)
	srv := NewServer(Backends{Agents: backend.URL, Policy: backend.URL}, keelgatejson.NewClient(logging.NewLogger()), testBrand)
	gw := httptest.NewServer(mcpkit.NewController("/mcp", srv).Handler())
	t.Cleanup(gw.Close)
	call := mcpCaller(t, gw.URL)
	call("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "t", "version": "0"}})
	return last, call
}

func TestAgentsUpdate_SendsAnEmptyListAndNoOmittedOne(t *testing.T) {
	last, call := recordingTools(t)
	lists := []string{"mcp_tools", "connectors", "grant_scopes", "environments"}
	for _, list := range lists {
		call("tools/call", map[string]any{"name": "agents.update", "arguments": map[string]any{"agent_type_id": "at-1", list: []any{}}})
		if got, ok := last.body[list].([]any); !ok || len(got) != 0 {
			t.Errorf("%s=[] sent %v, want the empty list", list, last.body)
		}
	}

	call("tools/call", map[string]any{"name": "agents.update", "arguments": map[string]any{"agent_type_id": "at-1", "name": "n"}})
	for _, list := range lists {
		if _, ok := last.body[list]; ok {
			t.Errorf("a new name alone sent %s: %v", list, last.body)
		}
	}
}

func TestPolicyLists_PassThePage(t *testing.T) {
	last, call := recordingTools(t)
	for _, tool := range []string{"policy.grants.list", "policy.roles.list"} {
		call("tools/call", map[string]any{"name": tool, "arguments": map[string]any{"limit": 100, "offset": 200}})
		if last.query != "limit=100&offset=200" {
			t.Errorf("%s: query %q, want the page", tool, last.query)
		}
		call("tools/call", map[string]any{"name": tool, "arguments": map[string]any{}})
		if last.query != "" {
			t.Errorf("%s without a page: query %q, want none", tool, last.query)
		}
	}
}

func TestVirtualModelTools_SayThatEnabledIsOffByDefault(t *testing.T) {
	_, call := recordingTools(t)
	listed, err := json.Marshal(call("tools/list", map[string]any{})["result"])
	if err != nil {
		t.Fatal(err)
	}
	var tools struct {
		Tools []struct {
			Name        string `json:"name"`
			InputSchema struct {
				Properties map[string]struct {
					Description string `json:"description"`
					Items       struct {
						Properties map[string]struct {
							Description string `json:"description"`
						} `json:"properties"`
					} `json:"items"`
				} `json:"properties"`
			} `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(listed, &tools); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, tool := range tools.Tools {
		if tool.Name != "models.virtual.create" && tool.Name != "models.virtual.update" {
			continue
		}
		seen++
		model := tool.InputSchema.Properties["enabled"].Description
		route := tool.InputSchema.Properties["routes"].Items.Properties["enabled"].Description
		for what, description := range map[string]string{"model": model, "route": route} {
			if !strings.Contains(description, "off unless true") {
				t.Errorf("%s: the %s's enabled says %q, want that it is off unless true", tool.Name, what, description)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("found %d of the 2 virtual model tools", seen)
	}
}

func TestRolesUpsert_RemovesABudgetBeforeItSavesTheRole(t *testing.T) {
	var (
		calls  []string
		refuse string
	)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		sent, _ := json.Marshal(body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+string(sent))
		w.Header().Set("Content-Type", "application/json")
		if r.Method == refuse {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer backend.Close()
	srv := NewServer(Backends{Policy: backend.URL}, keelgatejson.NewClient(logging.NewLogger()), testBrand)
	gw := httptest.NewServer(mcpkit.NewController("/mcp", srv).Handler())
	defer gw.Close()
	call := mcpCaller(t, gw.URL)
	call("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "t", "version": "0"}})

	patch := `PATCH /api/v1/policy/roles/ops/budget {"budget":null}`
	put := `PUT /api/v1/policy/roles {"role":"ops","scopes":["a:b:read"]}`
	tests := []struct {
		name      string
		extra     map[string]any
		refuse    string
		wantCalls []string
		wantSays  string
	}{
		{"no budget sends none", nil, "", []string{put}, ""},
		{"remove_budget", map[string]any{"remove_budget": true}, "", []string{patch, put}, ""},
		{"both budget and remove_budget", map[string]any{"remove_budget": true, "budget": map[string]any{"limit_usd": 5}}, "", nil, "not both"},
		{"the removal is refused", map[string]any{"remove_budget": true}, http.MethodPatch, []string{patch}, "Error"},
		{"the role is refused after it", map[string]any{"remove_budget": true}, http.MethodPut, []string{patch, put}, "budget is already removed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls, refuse = nil, tt.refuse
			args := map[string]any{"role": "ops", "scopes": []string{"a:b:read"}}
			maps.Copy(args, tt.extra)

			answer, err := json.Marshal(call("tools/call", map[string]any{"name": "policy.roles.upsert", "arguments": args}))
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(calls, tt.wantCalls) {
				t.Errorf("calls %q, want %q", calls, tt.wantCalls)
			}
			if failed := strings.Contains(string(answer), `"isError":true`); failed != (tt.wantSays != "") || !strings.Contains(string(answer), tt.wantSays) {
				t.Errorf("answer %s, want an error that says %q", answer, tt.wantSays)
			}
		})
	}
}
