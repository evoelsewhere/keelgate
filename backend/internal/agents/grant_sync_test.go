package agents

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func (m *mockRepository) ListProvisioningAgentTypes(context.Context) ([]AgentType, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []AgentType
	for _, at := range m.agentTypes {
		if at.State == AgentTypeStateProvisioning {
			out = append(out, *at)
		}
	}
	return out, nil
}

func (m *mockRepository) ListDeletingAgentTypes(context.Context) ([]AgentType, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []AgentType
	for _, at := range m.agentTypes {
		if at.State == AgentTypeStateDeleting {
			out = append(out, *at)
		}
	}
	return out, nil
}

// A deletion a restart left in deleting is finished by the sync pass. One that moved to deleting after this process
// started is left to its request.
func TestSyncGrants_FinishesAnInterruptedDeletion(t *testing.T) {
	tests := []struct {
		name         string
		updatedAt    time.Duration // relative to when the service started
		wantFinished bool
	}{
		{"interrupted by a restart", -time.Hour, true},
		{"a deletion whose request runs now", time.Second, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newMockRepository()
			ctx := seedGrantAgent(repo)
			row := repo.agentTypes["at-1"]
			row.State = AgentTypeStateDeleting
			rt := &mockRuntime{}
			svc := newGrantService(repo, rt)
			row.UpdatedAt = svc.started.Add(tt.updatedAt)

			svc.syncGrants(context.Background(), repo)

			_, err := repo.GetAgentType(ctx, "at-1")
			finished := errors.Is(err, ErrNotFound)
			if finished != tt.wantFinished {
				t.Errorf("finished %v, want %v", finished, tt.wantFinished)
			}
			if deprovisioned := len(rt.deprovisionedAgentTypes) == 1; deprovisioned != tt.wantFinished {
				t.Errorf("runtime deprovisioned %v, want %v", rt.deprovisionedAgentTypes, tt.wantFinished)
			}
		})
	}
}

func TestSyncGrants_WritesAGrantWhoseWriteFailed(t *testing.T) {
	repo := newMockRepository()
	ctx := seedGrantAgent(repo)
	var away atomic.Bool
	away.Store(true)
	rt := &grantRuntime{mockRuntime: &mockRuntime{}, hook: func(AgentType) error {
		if away.Load() {
			return errors.New("policy service away")
		}
		return nil
	}}
	svc := newGrantService(repo, rt)
	env := &EnvironmentService{agents: repo, grants: rt, logger: logging.NewLoggerWithOutput(io.Discard)}
	env.reReconcileAgents(ctx, []AgentType{storedAgent(t, repo)})
	time.Sleep(100 * time.Millisecond)

	away.Store(false)
	svc.syncGrants(context.Background(), repo)

	if writes := rt.written(); len(writes) != 1 {
		t.Errorf("grant writes %d, want the one that had failed", len(writes))
	}
}

func TestSyncGrants_OneAgentThatFailsDoesNotStopTheOthers(t *testing.T) {
	repo := newMockRepository()
	seedGrantAgent(repo)
	for _, id := range []string{"at-2", "at-3"} {
		at := storedAgent(t, repo)
		at.ID, at.Slug = id, id
		repo.agentTypes[id] = &at
	}
	rt := &grantRuntime{mockRuntime: &mockRuntime{}, hook: func(at AgentType) error {
		if at.ID == "at-2" {
			return errors.New("refused")
		}
		return nil
	}}

	newGrantService(repo, rt).syncGrants(context.Background(), repo)

	var written []string
	for _, at := range rt.written() {
		written = append(written, at.ID)
	}
	slices.Sort(written)
	if !slices.Equal(written, []string{"at-1", "at-3"}) {
		t.Errorf("written %v, want at-1 and at-3", written)
	}
}

// lateConnection is a connection that is registered once host is set.
type lateConnection struct{ host string }

func (l *lateConnection) ResolveConnection(context.Context, string, string) (string, string, bool, error) {
	return platformconns.AdapterAPIKey, l.host, l.host != "", nil
}

// policyStore is a policy service that keeps grants and counts the writes.
type policyStore struct {
	mu     sync.Mutex
	grants []map[string]any
	writes int
}

func (p *policyStore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch r.Method {
	case http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]any{"grants": p.grants})
	case http.MethodPost:
		var grant map[string]any
		_ = json.NewDecoder(r.Body).Decode(&grant)
		p.writes++
		grant["id"] = strings.Repeat("g", p.writes)
		p.grants = append(p.grants, grant)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(grant)
	case http.MethodDelete:
		p.writes++
		p.grants = slices.DeleteFunc(p.grants, func(g map[string]any) bool { return strings.HasSuffix(r.URL.Path, "/"+g["id"].(string)) })
		w.WriteHeader(http.StatusNoContent)
	default:
		p.writes++
		w.WriteHeader(http.StatusOK)
	}
}

func TestSyncGrants_AddsTheHostOfAConnectionRegisteredLater(t *testing.T) {
	store := &policyStore{}
	srv := httptest.NewServer(store)
	defer srv.Close()
	repo := newMockRepository()
	seedGrantAgent(repo)
	repo.agentTypes["at-1"].Connectors = []Connector{{Connection: "code", Actions: []string{"read"}}}
	log := logging.NewLoggerWithOutput(io.Discard)
	token := func(context.Context) (string, error) { return "t", nil }
	rt := NewRuntimeProvisioner(nil, RuntimeConfig{}, policyclient.NewClient(srv.URL, token, log), log)
	conn := &lateConnection{}
	rt.SetScopeResolver(NewScopeResolver(nil, conn))
	svc := newGrantService(repo, &mockRuntime{})
	svc.runtime = provisionerWithGrants{&mockRuntime{}, rt}
	svc.syncGrants(context.Background(), repo)

	conn.host = "git.acme.test"
	svc.syncGrants(context.Background(), repo)

	granted, err := json.Marshal(store.grants)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.grants) != 1 || !strings.Contains(string(granted), "egress:git.acme.test:connector") {
		t.Errorf("grants %s, want one that holds the host", granted)
	}
	before := store.writes
	svc.syncGrants(context.Background(), repo)
	if store.writes != before {
		t.Errorf("%d writes when nothing differs", store.writes-before)
	}
}

// provisionerWithGrants is the mock runtime whose grant writes go to a real provisioner.
type provisionerWithGrants struct {
	*mockRuntime
	grants *RuntimeProvisioner
}

func (p provisionerWithGrants) EnsureAgentGrant(ctx context.Context, at AgentType) error {
	return p.grants.EnsureAgentGrant(ctx, at)
}

func TestSyncGrants_FinishesACreationThatARestartInterrupted(t *testing.T) {
	away := errors.New("policy service away")
	tests := []struct {
		name         string
		createdAfter time.Duration
		provisionErr error
		wantState    AgentTypeState
	}{
		{"from before the start", -time.Hour, nil, AgentTypeStateActive},
		{"while the policy service is away", -time.Hour, away, AgentTypeStateProvisioning},
		{"a creation that runs now", time.Second, nil, AgentTypeStateProvisioning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newMockRepository()
			seedGrantAgent(repo)
			svc := newGrantService(repo, &mockRuntime{provisionAgentTypeErr: tt.provisionErr})
			repo.agentTypes["at-1"].State = AgentTypeStateProvisioning
			repo.agentTypes["at-1"].CreatedAt = time.Now().Add(tt.createdAfter)

			svc.syncGrants(context.Background(), repo)

			if got := storedAgent(t, repo).State; got != tt.wantState {
				t.Errorf("state %s, want %s", got, tt.wantState)
			}
		})
	}
}

// The budget of a creation that a restart cut off comes from the row, unless an edit has set one on the grant since.
func TestSyncGrants_FinishesACreationWithItsBudget(t *testing.T) {
	for name, tt := range map[string]struct {
		onGrant *AgentBudget
		want    float64
	}{
		"no grant yet":            {nil, 5},
		"an edit set another one": {&AgentBudget{LimitUSD: 9}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newMockRepository()
			seedGrantAgent(repo)
			row := repo.agentTypes["at-1"]
			row.State, row.CreatedAt, row.CreationBudget = AgentTypeStateProvisioning, time.Now().Add(-time.Hour), &AgentBudget{LimitUSD: 5}
			rt := &orderRuntime{mockRuntime: &mockRuntime{agentBudget: tt.onGrant}}

			newGrantService(repo, rt).syncGrants(context.Background(), repo)

			var got float64
			if rt.budget != nil {
				got = rt.budget.LimitUSD
			}
			if got != tt.want || storedAgent(t, repo).State != AgentTypeStateActive {
				t.Errorf("provisioned with a budget of %v, state %s: want %v (0 leaves the grant's) and active", got, storedAgent(t, repo).State, tt.want)
			}
		})
	}
}
