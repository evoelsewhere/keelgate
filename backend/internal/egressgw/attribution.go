package egressgw

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
)

var (
	// ErrUnattributed is returned for a request whose source address is not a
	// registered runtime instance: it came from no tenant network, or the
	// registry holds no instance there. Such a request is denied and counted.
	ErrUnattributed = errors.New("source address is not a registered runtime instance")
	// ErrInstanceUnusable is returned for an address the registry knows but
	// whose instance may not call platform services: an unbound pool
	// container, one still being created, or one that was lost.
	ErrInstanceUnusable = errors.New("runtime instance may not call platform services")
	// ErrRegistryUnavailable is returned when the registry cannot answer. The
	// proxy fails closed: it cannot tell a registered address from any other.
	ErrRegistryUnavailable = errors.New("instance registry unavailable")
)

// tenantResolver names the tenant whose network carried a connection.
// *TenantNetworks satisfies it.
type tenantResolver interface {
	TenantFor(local, remote netip.Addr) (tenant string, ok bool)
}

// instanceRegistry answers which instance holds an address.
// *InstanceCache satisfies it.
type instanceRegistry interface {
	Lookup(ctx context.Context, tenant string, addr netip.Addr) (agentsclient.Instance, error)
}

// Attribution is the runtime instance a request came from.
type Attribution struct {
	Instance agentsclient.Instance
	Remote   netip.Addr
}

// Attributor resolves the source address of a request to the runtime instance
// that holds it (docs/adr/2026-12-15-docker-runtime.md, Decision 3). The address
// is the only factor: the agent presents no secret. It stays trustworthy
// because the controller assigns each container its address before the
// container starts, the tenant network is the only network the container has,
// and the container cannot forge a source address with NET_RAW and NET_ADMIN
// dropped.
type Attributor struct {
	networks tenantResolver
	registry instanceRegistry
}

// NewAttributor builds the attributor over the tenant network table and the registry.
func NewAttributor(networks tenantResolver, registry instanceRegistry) *Attributor {
	return &Attributor{networks: networks, registry: registry}
}

// Attribute resolves the instance behind r. Any doubt is a denial: a
// connection that did not arrive on a tenant network, an address nobody holds,
// an answer for another address or tenant, and an instance that may not call
// platform services all fail.
func (a *Attributor) Attribute(r *http.Request) (Attribution, error) {
	remote, local, err := connectionAddrs(r)
	if err != nil {
		return Attribution{}, fmt.Errorf("%w: %w", ErrUnattributed, err)
	}
	tenant, ok := a.networks.TenantFor(local, remote)
	if !ok {
		return Attribution{}, fmt.Errorf("%w: %s is on no tenant network", ErrUnattributed, remote)
	}

	inst, err := a.registry.Lookup(r.Context(), tenant, remote)
	switch {
	case errors.Is(err, agentsclient.ErrInstanceNotFound):
		return Attribution{}, fmt.Errorf("%w: no instance at %s", ErrUnattributed, remote)
	case err != nil:
		return Attribution{}, fmt.Errorf("%w: %w", ErrRegistryUnavailable, err)
	}
	// A cached answer is checked against the request, never trusted for another address.
	held, parseErr := netip.ParseAddr(inst.Addr)
	if parseErr != nil || held.Unmap() != remote || inst.TenantID != tenant {
		return Attribution{}, fmt.Errorf("%w: the registry answer does not match %s", ErrUnattributed, remote)
	}
	if !inst.Usable() {
		return Attribution{}, fmt.Errorf("%w: %s instance %s is %s", ErrInstanceUnusable, inst.Kind, inst.ID, inst.State)
	}
	return Attribution{Instance: inst, Remote: remote}, nil
}

// connectionAddrs returns the peer address of the request and the local
// address of the listener it reached, both unmapped from IPv4-in-IPv6 form.
func connectionAddrs(r *http.Request) (remote, local netip.Addr, err error) {
	remoteAP, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("remote address %q: %w", r.RemoteAddr, err)
	}
	addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return netip.Addr{}, netip.Addr{}, errors.New("request carries no local address")
	}
	localAP, err := netip.ParseAddrPort(addr.String())
	if err != nil {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("local address %q: %w", addr, err)
	}
	return remoteAP.Addr().Unmap(), localAP.Addr().Unmap(), nil
}
