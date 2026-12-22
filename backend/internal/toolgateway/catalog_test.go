package toolgateway

import "testing"

func TestCatalogToolsFromSnapshots(t *testing.T) {
	snaps := []ServerSnapshot{
		{
			Server: Server{TenantID: "", Name: "keelgate"},
			State:  StateOK,
			Tools: []Tool{
				{Name: "agents.create", Description: "create an agent"},
			},
		},
		{
			Server: Server{TenantID: "acme", Name: "github"},
			State:  StateOK,
			Tools: []Tool{
				{Name: "create_issue"},
			},
		},
	}

	rows := CatalogToolsFromSnapshots(snaps)
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2: %+v", len(rows), rows)
	}

	byScope := map[string]CatalogTool{}
	for _, r := range rows {
		byScope[r.Scope] = r
	}

	keelgate, ok := byScope["mcp:keelgate:agents:create:use"]
	if !ok {
		t.Fatalf("missing keelgate tool scope; rows=%+v", rows)
	}
	if keelgate.TenantID != "" || keelgate.ServerSlug != "keelgate" || keelgate.ToolName != "agents.create" || keelgate.Description != "create an agent" {
		t.Errorf("keelgate row wrong: %+v", keelgate)
	}

	gh, ok := byScope["mcp:github:create_issue:use"]
	if !ok {
		t.Fatalf("missing github tool scope; rows=%+v", rows)
	}
	if gh.TenantID != "acme" || gh.ServerSlug != "github" {
		t.Errorf("github row wrong: %+v", gh)
	}
}
