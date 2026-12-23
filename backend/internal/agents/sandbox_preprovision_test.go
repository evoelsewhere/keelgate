package agents

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
)

// apiConnector is a read grant on the connection name.
func apiConnector(name string) Connector {
	return Connector{Connection: name, Actions: []string{"read"}}
}

// seedConnectorRun sets up a run whose agent type declares one connector,
// and installs a resolver whose registry decides whether that connector
// resolves. An empty registry models the window before connections.json is
// mounted, which is what a pre-provision at session start races.
func seedConnectorRun(t *testing.T, repo *mockRepository, svc *testServiceFacade, resolves bool) {
	t.Helper()
	at := seedAgentType(t, repo, AgentType{
		ID: "at-1", TenantID: "t-1", Slug: "bot",
		Connectors: []Connector{apiConnector("internal-api")},
	})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})

	entries := map[string]struct{ adapter, baseHost string }{}
	if resolves {
		entries["internal-api"] = struct{ adapter, baseHost string }{platformconns.AdapterAPIKey, "api.example.com"}
	}
	svc.run.SetScopeResolver(NewScopeResolver(nil, stubConns{entries: entries}))
}

// On-demand provisioning is a correctness requirement, not a latency
// optimization: the agent is asking for a shell now. An unresolved registry
// still yields a sandbox.
func TestProvisionSandbox_OnDemandProceedsWhileRegistryUnresolved(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	seedConnectorRun(t, repo, svc, false)
	rt.sandboxEndpoint = "10.0.0.5:50051"

	sandbox, err := svc.run.ProvisionSandbox(context.Background(), "run-1", "", false)
	if err != nil {
		t.Fatalf("on-demand provisioning failed: %v", err)
	}
	if sandbox.Endpoint != "10.0.0.5:50051" {
		t.Errorf("endpoint = %q, want 10.0.0.5:50051", sandbox.Endpoint)
	}
}

// Without the flag the request is on-demand, which provisions even while the
// registry is unresolved. This is the compatibility half: an older
// session-manager sends no flag and keeps working.
func TestHandleProvisionSandbox_NoFlagIsOnDemand(t *testing.T) {
	c, repo, rt, _ := newTestController(t)
	seedConnectorRunForController(t, repo, c, false)
	rt.sandboxEndpoint = "10.0.0.5:50051"

	w := httptest.NewRecorder()
	c.handleProvisionSandbox(w, callbackReq(http.MethodPost, "/internal/runs/run-1/provision-sandbox", ""))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if rt.provisionSandboxCalls != 1 {
		t.Errorf("provisionSandboxCalls = %d, want 1", rt.provisionSandboxCalls)
	}
}

// seedConnectorRunForController is seedConnectorRun for the handler tests, which build a
// Controller rather than the service facade.
func seedConnectorRunForController(t *testing.T, repo *mockRepository, c *Controller, resolves bool) {
	t.Helper()
	at := seedAgentType(t, repo, AgentType{
		ID: "at-1", TenantID: "t-1", Slug: "bot",
		Connectors: []Connector{apiConnector("internal-api")},
	})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})

	entries := map[string]struct{ adapter, baseHost string }{}
	if resolves {
		entries["internal-api"] = struct{ adapter, baseHost string }{platformconns.AdapterAPIKey, "api.example.com"}
	}
	c.runs.SetScopeResolver(NewScopeResolver(nil, stubConns{entries: entries}))
}

// errConns models a connection registry that fails rather than returning an
// empty answer.
type errConns struct{}

func (errConns) ResolveConnection(_ context.Context, _, _ string) (string, string, bool, error) {
	return "", "", false, errors.New("registry unavailable")
}

// On demand it still provisions: the agent is asking for a shell now.
func TestProvisionSandbox_OnDemandProceedsOnResolverError(t *testing.T) {
	svc, repo, rt, _ := newTestService(t)
	at := seedAgentType(t, repo, AgentType{
		ID: "at-1", TenantID: "t-1", Slug: "bot",
		Connectors: []Connector{apiConnector("internal-api")},
	})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t-1", AgentTypeID: at.ID, State: RunStateActive})
	svc.run.SetScopeResolver(NewScopeResolver(nil, errConns{}))
	rt.sandboxEndpoint = "10.0.0.5:50051"

	if _, err := svc.run.ProvisionSandbox(context.Background(), "run-1", "", false); err != nil {
		t.Fatalf("on-demand provisioning failed: %v", err)
	}
	if rt.provisionSandboxCalls != 1 {
		t.Errorf("provisionSandboxCalls = %d, want 1", rt.provisionSandboxCalls)
	}
}
