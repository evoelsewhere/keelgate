package identity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// PrincipalExtractor extracts a verified Principal from an inbound HTTP request.
//
// Agents make plain HTTP calls and never handle identity material. The
// enforcement proxy attributes each call to a runtime instance by its network
// address (docs/adr/2026-12-15-docker-runtime.md, Decision 3) and asks the
// identity service about that instance; InstancePrincipalExtractor turns the
// question into the instance's Principal.
type PrincipalExtractor interface {
	Extract(r *http.Request) (*Principal, error)
}

// instanceLookup is the registry read the extractor makes: which runtime
// instance holds the address on the tenant's network. *agents.Client satisfies it.
type instanceLookup interface {
	LookupInstance(ctx context.Context, tenant string, addr netip.Addr) (agentsclient.Instance, error)
}

// InstancePrincipalExtractor derives the Principal of a runtime instance.
//
// The request must carry the verified SYSTEM token of the egress gateway: only
// the proxy attributes traffic, and it is the only caller whose word about an
// address the identity service accepts. The instance is named in the
// X-Keelgate-Instance-* headers. The extractor never trusts them: it reads the
// registry at the address and refuses an instance whose id or tenant differs,
// that is still being created or already lost, or that holds no agent
// identity (an unbound pool container).
//
// The Principal is the agent principal of the instance's agent type, with the
// run recorded as a claim for a sandbox.
type InstancePrincipalExtractor struct {
	instances instanceLookup
	slugs     AgentTypeSlugs
}

// NewInstancePrincipalExtractor constructs the extractor over the instance
// registry client and the agent type table.
func NewInstancePrincipalExtractor(instances instanceLookup, slugs AgentTypeSlugs) *InstancePrincipalExtractor {
	return &InstancePrincipalExtractor{instances: instances, slugs: slugs}
}

// boundInstance reads the instance at the address and checks that it is the one named, live and bound to an agent.
func (x *InstancePrincipalExtractor) boundInstance(ctx context.Context, id, tenant string, addr netip.Addr) (agentsclient.Instance, error) {
	inst, err := x.instances.LookupInstance(ctx, tenant, addr)
	switch {
	case errors.Is(err, agentsclient.ErrInstanceNotFound):
		return agentsclient.Instance{}, fmt.Errorf("%w: no instance at the address", ErrInstanceMismatch)
	case err != nil:
		return agentsclient.Instance{}, fmt.Errorf("%w: %w", ErrRegistryUnavailable, err)
	case inst.ID != id || inst.TenantID != tenant:
		return agentsclient.Instance{}, ErrInstanceMismatch
	case inst.Kind == agentsclient.InstanceKindPool:
		return agentsclient.Instance{}, ErrInstanceNotBound
	case !inst.Usable():
		return agentsclient.Instance{}, ErrInstanceNotLive
	case inst.AgentTypeID == "" || (inst.Kind == agentsclient.InstanceKindSandbox && inst.RunID == ""):
		return agentsclient.Instance{}, ErrInstanceNotBound
	}
	return inst, nil
}

// Extract returns the Principal of the instance the request names.
func (x *InstancePrincipalExtractor) Extract(r *http.Request) (*Principal, error) {
	ctx := r.Context()
	if !mw.IsSystemCaller(ctx, token.ComponentEgressGateway) {
		return nil, ErrNotEgressGateway
	}

	id := r.Header.Get(token.HeaderInstanceID)
	tenant := r.Header.Get(token.HeaderInstanceTenant)
	addr, addrErr := netip.ParseAddr(r.Header.Get(token.HeaderInstanceAddr))
	if id == "" || tenant == "" || addrErr != nil {
		return nil, ErrInstanceReference
	}

	inst, err := x.boundInstance(ctx, id, tenant, addr)
	if err != nil {
		return nil, err
	}

	slug, err := x.slugs.AgentTypeSlug(ctx, tenant, inst.AgentTypeID)
	if err != nil {
		return nil, fmt.Errorf("resolve agent type of the instance: %w", err)
	}

	claims := map[string]string{
		token.ClaimAgentSlug:    slug,
		token.ClaimAgentTypeID:  inst.AgentTypeID,
		token.ClaimInstanceID:   inst.ID,
		token.ClaimInstanceKind: inst.Kind,
	}
	if inst.RunID != "" {
		claims[token.ClaimRunID] = inst.RunID
	}
	return &Principal{
		ID:             token.AgentPrincipalID(tenant, slug),
		Type:           PrincipalTypeAgent,
		TenantID:       tenant,
		DisplayName:    slug,
		IdentitySource: IdentitySourceAttested,
		Claims:         claims,
	}, nil
}
