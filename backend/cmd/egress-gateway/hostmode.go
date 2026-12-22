package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel"

	egc "github.com/evoelsewhere/keelgate/backend/cmd/egress-gateway/config"
	"github.com/evoelsewhere/keelgate/backend/internal/egressgw"
	"github.com/evoelsewhere/keelgate/backend/internal/identityproxy"
	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// platformReadHeaderTimeout bounds how long a client may take to send the headers of a request.
const platformReadHeaderTimeout = 10 * time.Second

// hostMode is the wiring of the enforcement proxy's host mode: the gate every
// request passes, the listener of each platform route and the background work
// that keeps the instance, token and delegation caches current (the registry change feed arrives on Redis)
// (docs/adr/2026-12-15-docker-runtime.md, Decision 2).
type hostMode struct {
	gate        *egressgw.HostGate
	policies    *egressgw.TenantPolicies
	servers     []*http.Server
	networks    *egressgw.TenantNetworks
	instances   *egressgw.InstanceCache
	tokens      *identityproxy.InstanceTokens
	delegations *identityproxy.DelegationManager
	redis       *redis.Client
	logger      logging.Logger
}

// instanceInvalidators drops what each cache holds for an instance that was
// bound again or removed.
type instanceInvalidators struct {
	tokens      *identityproxy.InstanceTokens
	delegations *identityproxy.DelegationManager
}

func (i instanceInvalidators) InvalidateInstance(tenant, instanceID string) {
	i.tokens.Invalidate(tenant, instanceID)
	i.delegations.Forget(instanceID)
}

// initHostMode builds the host proxy from the configuration. It fails when the
// layout is invalid or the tenant network table cannot be read: with either
// missing no request could be attributed, and the proxy must not start
// serving as if it could.
func initHostMode(logger logging.Logger, identity *identityclient.Client, agents *agentsclient.Client, selfToken func(context.Context) (string, error), rc *redis.Client) (*hostMode, error) {
	cfg := egc.Current
	routes, err := platformRoutes(cfg.Host.Routes)
	if err != nil {
		return nil, err
	}
	// Agents export telemetry through the proxy, their only way off the tenant network.
	if collector := observability.CollectorURL(); collector != nil {
		routes = append(routes, egressgw.PlatformRoute{
			Alias: observability.CollectorAlias, Port: observability.CollectorPort, Upstream: collector, NoToken: true, GRPC: true,
		})
	}
	if err = (egressgw.HostConfig{Routes: routes}).Validate(); err != nil {
		return nil, fmt.Errorf("host layout: %w", err)
	}
	networks, err := egressgw.LoadTenantNetworks(cfg.Host.TenantNetworksPath, logger)
	if err != nil {
		return nil, fmt.Errorf("load tenant networks: %w", err)
	}

	instances := egressgw.NewInstanceCache(agents, cfg.InstanceMaxAge(), logger)
	tokens := identityproxy.NewInstanceTokens(identity, selfToken, logger, identityproxy.Config{})
	delegations := identityproxy.NewDelegationManager(identity, selfToken, logger, identityproxy.Config{})
	metrics, err := egressgw.NewHostMetrics(otel.Meter("github.com/evoelsewhere/keelgate/backend/internal/egressgw"))
	if err != nil {
		return nil, fmt.Errorf("host metrics: %w", err)
	}
	// The proxy decides every request itself: it loads each tenant's bundle from the policy service with
	// its component token and evaluates keelgate.authz in-process. The policy data names the identity
	// JWKS by its alias, which on a tenant network is the proxy, so the evaluator dials the real service.
	policies := egressgw.NewTenantPolicies(
		policyclient.NewClient(cfg.Policy.PolicyServiceInternalURL, selfToken, logger),
		policyDials(routes), 0, 0, logger)
	gate := egressgw.NewHostGate(
		egressgw.NewAttributor(networks, instances),
		tokens, delegations,
		policies,
		metrics, logger,
	)

	h := &hostMode{
		policies: policies, gate: gate, networks: networks, instances: instances, tokens: tokens, delegations: delegations,
		redis: rc, logger: logger,
	}
	// The forward leg to the control network: a plain transport, since the
	// platform services are internal, traced like every other client call.
	transport := httpclient.NewTracingTransport("github.com/evoelsewhere/keelgate/backend/internal/egressgw/platform", "", http.DefaultTransport)
	for _, route := range routes {
		srv := &http.Server{Addr: fmt.Sprintf(":%d", route.Port), ReadHeaderTimeout: platformReadHeaderTimeout}
		if route.GRPC {
			// Not traced: a span for each export would add to the telemetry it carries.
			srv.Handler = egressgw.NewPlatformHandler(gate, route, egressgw.NewGRPCTransport(), logger)
			srv.Protocols = egressgw.GRPCListenerProtocols()
		} else {
			srv.Handler = egressgw.NewPlatformHandler(gate, route, transport, logger)
		}
		h.servers = append(h.servers, srv)
	}
	return h, nil
}

// platformRoutes parses the configured routes.
func platformRoutes(configured []egc.HostRoute) ([]egressgw.PlatformRoute, error) {
	routes := make([]egressgw.PlatformRoute, 0, len(configured))
	for _, r := range configured {
		upstream, err := url.Parse(r.Upstream)
		if err != nil {
			return nil, fmt.Errorf("platform route %q: upstream: %w", r.Alias, err)
		}
		routes = append(routes, egressgw.PlatformRoute{Alias: r.Alias, Port: r.Port, Upstream: upstream, NoToken: r.NoToken, Paths: r.Paths})
	}
	return routes, nil
}

// start runs the platform listeners and the background loops until ctx ends.
func (h *hostMode) start(ctx context.Context) {
	go h.networks.Watch(ctx)
	go h.policies.Run(ctx)
	go h.tokens.Run(ctx)
	go h.delegations.Run(ctx)
	go egressgw.WatchInstanceChanges(ctx, redisSubscriber(h.redis), h.instances, h.logger, instanceInvalidators{h.tokens, h.delegations})
	for _, srv := range h.servers {
		go func() {
			h.logger.Info(ctx, "Starting platform listener", logging.Field{Key: "addr", Value: srv.Addr})
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				h.logger.Error(ctx, "platform listener error",
					logging.Field{Key: "addr", Value: srv.Addr}, logging.Field{Key: "error", Value: err.Error()})
			}
		}()
	}
}

// shutdown stops the platform listeners.
func (h *hostMode) shutdown(ctx context.Context) {
	for _, srv := range h.servers {
		if err := srv.Shutdown(ctx); err != nil {
			h.logger.Error(ctx, "platform listener forced shutdown",
				logging.Field{Key: "addr", Value: srv.Addr}, logging.Field{Key: "error", Value: err.Error()})
		}
	}
}

// redisSubscriber opens a Redis pub/sub subscription. It waits for the server to
// confirm it, so a subscription that never took hold is an error rather than
// silence, and it ends the messages channel when the connection is closed.
func redisSubscriber(rc *redis.Client) egressgw.ChangeSubscriber {
	return func(ctx context.Context, channel string) (<-chan []byte, func(), error) {
		ps := rc.Subscribe(ctx, channel)
		if _, err := ps.Receive(ctx); err != nil {
			_ = ps.Close()
			return nil, nil, fmt.Errorf("subscribe to %s: %w", channel, err)
		}
		out := make(chan []byte)
		go func() {
			defer close(out)
			for msg := range ps.Channel() {
				select {
				case out <- []byte(msg.Payload):
				case <-ctx.Done():
					return
				}
			}
		}()
		return out, func() { _ = ps.Close() }, nil
	}
}

// policyDials maps the host:port of each platform alias, as the policy data
// names it, to the host:port of its service on the control network.
func policyDials(routes []egressgw.PlatformRoute) map[string]string {
	dial := make(map[string]string, len(routes))
	for _, r := range routes {
		dial[fmt.Sprintf("%s:%d", r.Alias, r.Port)] = r.Upstream.Host
	}
	return dial
}
