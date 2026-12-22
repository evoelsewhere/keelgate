package identity

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

type fakeRegistry struct {
	inst  agentsclient.Instance
	err   error
	calls []string
}

func (f *fakeRegistry) LookupInstance(_ context.Context, tenant string, addr netip.Addr) (agentsclient.Instance, error) {
	f.calls = append(f.calls, tenant+"@"+addr.String())
	return f.inst, f.err
}

type fakeSlugs struct {
	slug string
	err  error
}

func (f fakeSlugs) AgentTypeSlug(context.Context, string, string) (string, error) {
	return f.slug, f.err
}

// gatewayRequest is the request the egress gateway makes about instance c1 of acme at 10.7.0.4.
func gatewayRequest(component string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/exchange/instance", nil)
	r.Header.Set(token.HeaderInstanceID, "c1")
	r.Header.Set(token.HeaderInstanceTenant, "acme")
	r.Header.Set(token.HeaderInstanceAddr, "10.7.0.4")
	if component != "" {
		r = r.WithContext(token.WithClaims(r.Context(), &token.PlatformClaims{Keelgate: token.KeelgateClaims{
			PrincipalType: token.PrincipalTypeSystem, DisplayName: component,
		}}))
	}
	return r
}

func boundAgent() agentsclient.Instance {
	return agentsclient.Instance{
		ID: "c1", TenantID: "acme", Kind: agentsclient.InstanceKindAgent, AgentTypeID: "at-1",
		Addr: "10.7.0.4", State: agentsclient.InstanceStateBound, Generation: 2,
	}
}

func TestInstancePrincipalExtractor_AgentAndSandbox(t *testing.T) {
	sandbox := boundAgent()
	sandbox.Kind, sandbox.RunID = agentsclient.InstanceKindSandbox, "run-9"

	tests := []struct {
		name    string
		inst    agentsclient.Instance
		wantRun string
	}{
		{"agent instance", boundAgent(), ""},
		{"sandbox instance", sandbox, "run-9"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reg := &fakeRegistry{inst: tc.inst}
			x := NewInstancePrincipalExtractor(reg, fakeSlugs{slug: "deploy-bot"})
			p, err := x.Extract(gatewayRequest(token.ComponentEgressGateway))
			if err != nil {
				t.Fatalf("Extract: %v", err)
			}
			if p.ID != "agent:acme/deploy-bot" || p.Type != PrincipalTypeAgent || p.TenantID != "acme" ||
				p.DisplayName != "deploy-bot" || p.IdentitySource != IdentitySourceAttested {
				t.Errorf("principal = %+v", p)
			}
			if p.Claims[token.ClaimAgentSlug] != "deploy-bot" || p.Claims[token.ClaimAgentTypeID] != "at-1" ||
				p.Claims[token.ClaimInstanceID] != "c1" || p.Claims[token.ClaimInstanceKind] != tc.inst.Kind ||
				p.Claims[token.ClaimRunID] != tc.wantRun {
				t.Errorf("claims = %v", p.Claims)
			}
			if len(reg.calls) != 1 || reg.calls[0] != "acme@10.7.0.4" {
				t.Errorf("registry calls = %v", reg.calls)
			}
		})
	}
}

// Only the egress gateway may ask: any other caller, or none, never reaches the registry.
func TestInstancePrincipalExtractor_RequiresTheGateway(t *testing.T) {
	for _, component := range []string{"", "keelgate-agents", "inference-gateway"} {
		reg := &fakeRegistry{inst: boundAgent()}
		x := NewInstancePrincipalExtractor(reg, fakeSlugs{slug: "deploy-bot"})
		if _, err := x.Extract(gatewayRequest(component)); !errors.Is(err, ErrNotEgressGateway) {
			t.Errorf("caller %q: err = %v, want ErrNotEgressGateway", component, err)
		}
		if len(reg.calls) != 0 {
			t.Errorf("caller %q reached the registry", component)
		}
	}
	// A human whose display name is the component name is still not the gateway.
	r := gatewayRequest("")
	r = r.WithContext(token.WithClaims(r.Context(), &token.PlatformClaims{Keelgate: token.KeelgateClaims{
		PrincipalType: token.PrincipalTypeHuman, DisplayName: token.ComponentEgressGateway,
	}}))
	if _, err := NewInstancePrincipalExtractor(&fakeRegistry{}, fakeSlugs{}).Extract(r); !errors.Is(err, ErrNotEgressGateway) {
		t.Errorf("a human named egress-gateway: err = %v, want ErrNotEgressGateway", err)
	}
}

func TestInstancePrincipalExtractor_Refusals(t *testing.T) {
	pool := boundAgent()
	pool.Kind, pool.AgentTypeID, pool.State = agentsclient.InstanceKindPool, "", agentsclient.InstanceStateReady
	lost := boundAgent()
	lost.State = agentsclient.InstanceStateLost
	creating := boundAgent()
	creating.State = agentsclient.InstanceStateCreating
	otherID := boundAgent()
	otherID.ID = "c2"
	otherTenant := boundAgent()
	otherTenant.TenantID = "globex"
	noType := boundAgent()
	noType.AgentTypeID = ""
	sandboxNoRun := boundAgent()
	sandboxNoRun.Kind = agentsclient.InstanceKindSandbox

	tests := []struct {
		name    string
		reg     *fakeRegistry
		slugs   fakeSlugs
		mutate  func(*http.Request)
		wantErr error
	}{
		{"pool instance holds no identity", &fakeRegistry{inst: pool}, fakeSlugs{}, nil, ErrInstanceNotBound},
		{"lost instance", &fakeRegistry{inst: lost}, fakeSlugs{}, nil, ErrInstanceNotLive},
		{"instance still being created", &fakeRegistry{inst: creating}, fakeSlugs{}, nil, ErrInstanceNotLive},
		{"address now belongs to another instance", &fakeRegistry{inst: otherID}, fakeSlugs{}, nil, ErrInstanceMismatch},
		{"address now belongs to another tenant", &fakeRegistry{inst: otherTenant}, fakeSlugs{}, nil, ErrInstanceMismatch},
		{"no instance at the address", &fakeRegistry{err: agentsclient.ErrInstanceNotFound}, fakeSlugs{}, nil, ErrInstanceMismatch},
		{"agent instance without an agent type", &fakeRegistry{inst: noType}, fakeSlugs{}, nil, ErrInstanceNotBound},
		{"sandbox without a run", &fakeRegistry{inst: sandboxNoRun}, fakeSlugs{}, nil, ErrInstanceNotBound},
		{"registry unreachable", &fakeRegistry{err: errors.New("connection refused")}, fakeSlugs{}, nil, ErrRegistryUnavailable},
		{"agent type gone", &fakeRegistry{inst: boundAgent()}, fakeSlugs{err: ErrAgentNotFound}, nil, ErrAgentNotFound},
		{"no instance id header", &fakeRegistry{inst: boundAgent()}, fakeSlugs{}, func(r *http.Request) { r.Header.Del(token.HeaderInstanceID) }, ErrInstanceReference},
		{"no tenant header", &fakeRegistry{inst: boundAgent()}, fakeSlugs{}, func(r *http.Request) { r.Header.Del(token.HeaderInstanceTenant) }, ErrInstanceReference},
		{"bad address header", &fakeRegistry{inst: boundAgent()}, fakeSlugs{}, func(r *http.Request) { r.Header.Set(token.HeaderInstanceAddr, "not-an-ip") }, ErrInstanceReference},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := gatewayRequest(token.ComponentEgressGateway)
			if tc.mutate != nil {
				tc.mutate(r)
			}
			p, err := NewInstancePrincipalExtractor(tc.reg, tc.slugs).Extract(r)
			if !errors.Is(err, tc.wantErr) || p != nil {
				t.Fatalf("Extract = %+v, %v; want %v", p, err, tc.wantErr)
			}
		})
	}
}
