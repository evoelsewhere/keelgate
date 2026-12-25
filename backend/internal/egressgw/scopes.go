package egressgw

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// ServiceName is the service identity the egress gateway uses when registering
// scopes with the policy service. It must match the SYSTEM token's component
// name, and it becomes registered_by on the scopes it declares.
const ServiceName = "egress-gateway"

// readConnectionsScope is the scope guarding the read-only connections catalog
// (GET /api/v1/connections, served by keelgate-agents, which enforces it too).
const readConnectionsScope = "platform:connections:read"

// writeConnectionsScope is the connection-management scope. keelgate-agents
// binds its write routes to it; the gateway only publishes it.
const writeConnectionsScope = "platform:connections:write"

// openEgressScope is the open egress posture: any host. Its two-part form
// covers every egress:<host>:connect. Declaring it puts it in the platform-admin
// set, which bounds who may give an autonomous agent its own egress.
const openEgressScope = "egress:connect"

// ReadRoutes returns the route-to-scope binding for the connections catalog, so
// the ingress policy check and the enforcement proxy enforce its scope.
func ReadRoutes() []routescopes.RouteScope {
	return []routescopes.RouteScope{
		{PathPrefix: "/api/v1/connections", Method: "GET", RequiredScope: readConnectionsScope},
	}
}

// ReadScope returns the scope declaration for the read-only connections catalog.
func ReadScope() routescopes.ScopeDeclaration {
	return routescopes.ScopeDeclaration{
		Scope:        readConnectionsScope,
		ResourceType: "platform",
		PathSegments: []string{"connections"},
		Action:       "read",
		Description:  "Read the egress-gateway connection catalog",
	}
}

// WriteScope returns the declaration for the connection-management scope. The
// gateway binds no route to it. See writeConnectionsScope.
func WriteScope() routescopes.ScopeDeclaration {
	return routescopes.ScopeDeclaration{
		Scope:        writeConnectionsScope,
		ResourceType: "platform",
		PathSegments: []string{"connections"},
		Action:       "write",
		Description:  "Add, change and delete connections in the console",
	}
}

// OpenEgressScope returns the declaration for the open egress posture. It is
// declaration-only: the egress gateway matches hosts against grants, not routes.
func OpenEgressScope() routescopes.ScopeDeclaration {
	return routescopes.ScopeDeclaration{
		Scope:        openEgressScope,
		ResourceType: "egress",
		Action:       "connect",
		Description:  "Reach any external host from an agent sandbox; covers every egress:<host>:connect",
	}
}

// scopesPerConnectionHint sizes the declaration slice up front: every
// connection contributes the two covering parents plus at least one adapter
// action. It is a capacity hint, never a limit.
const scopesPerConnectionHint = 3

// ConnectionScopes builds the per-connection scope vocabulary for the policy
// service from the supplied connections and their registered adapters.
//
// Each connection emits one declaration per action its adapter can classify,
// carrying the adapter's requires edges resolved to full same-connection
// scopes. It also emits the covering parents "connection:<name>:read" and
// "connection:<name>:write", which the scope_covers prefix rule makes cover
// every category and qualifier beneath them. The result is sorted
// by Scope so registration is order-stable.
//
// A connection whose adapter is not registered is skipped. The broker rejects
// calls to it with ErrUnsupportedAdapter, so publishing its scopes would leave
// dangling vocabulary entries.
func ConnectionScopes(conns []*credentials.Connection, registry *AdapterRegistry) []routescopes.ScopeDeclaration {
	if registry == nil {
		return nil
	}

	decls := make([]routescopes.ScopeDeclaration, 0, len(conns)*scopesPerConnectionHint)
	seen := make(map[string]struct{})

	for _, conn := range conns {
		if conn == nil {
			continue
		}
		adapter, ok := registry.Lookup(conn.Adapter)
		if !ok {
			continue
		}

		// Covering parents: connection:<name>:read / :write cover every
		// category (and repository qualifier) of the matching verb by prefix.
		for _, verb := range []string{"read", "write"} {
			if d, fresh := dedupe(seen, routescopes.ScopeDeclaration{
				Scope:        policy.DeriveRequiredScope(resourceType, []string{conn.Name}, verb),
				ResourceType: resourceType,
				PathSegments: []string{conn.Name},
				Action:       verb,
				Description:  fmt.Sprintf("Every %s action on the %q connection, all resources (covering parent)", verb, conn.Name),
			}); fresh {
				decls = append(decls, d)
			}
		}

		for _, action := range adapter.Actions() {
			requires := make([]string, 0, len(action.Requires))
			for _, r := range action.Requires {
				segs, verb := connectionScopeParts(conn.Name, r)
				requires = append(requires, policy.DeriveRequiredScope(resourceType, segs, verb))
			}
			// An adapter action fragment ("issues:write", "contents:read", "use")
			// carries its own category. Split it so the stored PathSegments and
			// Action match the scope grammar the platform's ScopeCovers rule
			// uses (last segment = action, middle = path): "issues:write"
			// becomes path [name, issues] + action write, not path [name] +
			// action "issues:write". The Scope string itself is unchanged.
			pathSegs, verb := connectionScopeParts(conn.Name, action.Action)
			if d, fresh := dedupe(seen, routescopes.ScopeDeclaration{
				Scope:        policy.DeriveRequiredScope(resourceType, pathSegs, verb),
				ResourceType: resourceType,
				PathSegments: pathSegs,
				Action:       verb,
				Description:  fmt.Sprintf("%s: %s", conn.Name, action.Description),
				Requires:     requires,
			}); fresh {
				decls = append(decls, d)
			}
		}
	}

	slices.SortFunc(decls, func(a, b routescopes.ScopeDeclaration) int { return cmp.Compare(a.Scope, b.Scope) })
	return decls
}

// connectionScopeParts renders a connection scope in the grammar's shape: the
// path segments and the final action. The fragment's category becomes a path
// suffix after the connection name, so "issues:write" on connection "gh" is
// path [gh, issues] with action "write". A category-less fragment ("use")
// yields path [gh] and "use" as the action.
func connectionScopeParts(name, actionFragment string) (path []string, action string) {
	category, verb := splitActionFragment(actionFragment)
	path = []string{name}
	if category != "" {
		path = append(path, strings.Split(category, ":")...)
	}
	return path, verb
}

// AllScopes is the full set of scope declarations the gateway publishes: the
// static platform:connections:read, platform:connections:write and
// egress:connect scopes, plus the per-connection connection:<name>:<action>
// scopes for every connection in conns. The static scopes are always
// published; the connection scopes vary with the connection registry.
func AllScopes(conns []*credentials.Connection, registry *AdapterRegistry) []routescopes.ScopeDeclaration {
	return append([]routescopes.ScopeDeclaration{ReadScope(), WriteScope(), OpenEgressScope()}, ConnectionScopes(conns, registry)...)
}

// dedupe returns the declaration if its Scope has not been emitted yet,
// recording the scope in seen. fresh is false on a duplicate.
func dedupe(seen map[string]struct{}, d routescopes.ScopeDeclaration) (routescopes.ScopeDeclaration, bool) {
	if _, ok := seen[d.Scope]; ok {
		return routescopes.ScopeDeclaration{}, false
	}
	seen[d.Scope] = struct{}{}
	return d, true
}

// connLister enumerates the connections whose vocabulary is being published,
// and whose catalog the read controller serves.
type connLister interface {
	ListByTenant(ctx context.Context, tenantID string) ([]*credentials.Connection, error)
}

// publishedConnections is the registry the publisher reads.
type publishedConnections interface {
	// ListAndComplete returns the connections of the tenant, "" for every tenant,
	// and whether one that is neither listed nor refused is gone.
	ListAndComplete(tenantID string) (conns []*credentials.Connection, refused []string, complete bool)
}

// ScopePublisher publishes the connection:<name>:<action> vocabulary to the
// policy service. It is driven by the connection registry:
//
//   - at startup, Publish(ctx, "") registers every connection across all
//     tenants, since ListByTenant("") returns all of them;
//   - on a registry reload, the gateway republishes the same way.
//
// The policy service upserts scopes, so republishing never disturbs an
// unaffected entry. It also takes the scopes left out from every grant and
// role, for good, so that is asked for only while the list is complete, and not
// for the scopes of a refused connection.
type ScopePublisher struct {
	conns    publishedConnections
	registry *AdapterRegistry
	client   *routescopes.Client
	logger   logging.Logger
}

// NewScopePublisher constructs a ScopePublisher.
func NewScopePublisher(conns publishedConnections, registry *AdapterRegistry, client *routescopes.Client, logger logging.Logger) *ScopePublisher {
	return &ScopePublisher{conns: conns, registry: registry, client: client, logger: logger}
}

// Publish lists tenantID's connections (tenantID == "" lists ALL) and registers
// their connection:<name>:<action> scopes with the policy service. It makes one
// attempt; routescopes.KeepRegistered owns the retry.
func (p *ScopePublisher) Publish(ctx context.Context, tenantID string) error {
	conns, refused, prune := p.conns.ListAndComplete(tenantID)
	keep := make([]string, len(refused))
	for i, name := range refused {
		keep[i] = resourceType + ":" + name + ":"
	}
	if err := p.client.RegisterWithPrune(ctx, ServiceName, ReadRoutes(), AllScopes(conns, p.registry), prune, keep...); err != nil {
		return fmt.Errorf("register scopes: %w", err)
	}
	p.logger.Info(ctx, "connection scope vocabulary registered with policy service",
		logging.Field{Key: "service", Value: ServiceName},
		logging.Field{Key: "tenant_id", Value: tenantID},
		logging.Field{Key: "connections", Value: len(conns)},
		logging.Field{Key: "refused", Value: len(refused)},
		logging.Field{Key: "pruned", Value: prune})
	return nil
}
