package keelgatemcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
