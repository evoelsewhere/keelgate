package egressgw

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/otel/metric"

	platformapi "github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// Host mode (docs/adr/2026-12-15-docker-runtime.md, Decision 2) makes the
// egress gateway the one enforcement proxy of a host. It takes four steps per
// request:
//
//  1. Attribute: the source address resolves to a runtime instance through the
//     registry. An address that is not registered is denied and logged.
//  2. Token: the platform JWT of that instance comes from the token cache.
//  3. Decide: the tenant's authz policy is evaluated in-process (TenantPolicies)
//     after the token was injected, so the policy validates the token the
//     service receives.
//  4. Forward: a platform service gets Authorization: Bearer <platform JWT>.
//     An external host runs the existing CONNECT, broker and credential path.
//
// Everything denies by default. A registry, token or policy failure fails closed,
// and so does a proxy that is down, because a tenant network has no other route.

// Reasons the host proxy denies a request, the value of the denial counter's reason attribute.
const (
	HostDenyUnattributed        = "unattributed"
	HostDenyInstanceUnusable    = "instance_unusable"
	HostDenyRegistryUnavailable = "registry_unavailable"
	HostDenyTokenRefused        = "token_refused"
	HostDenyTokenUnavailable    = "token_unavailable"
	HostDenyPolicyDenied        = "policy_denied"
	HostDenyPolicyUnavailable   = "policy_unavailable"
	HostDenyUnsupportedMethod   = "unsupported_method"
	HostDenyPathNotServed       = "path_not_served"
)

// HostMetrics counts what the host proxy denies.
type HostMetrics struct {
	denied metric.Int64Counter
}

// NewHostMetrics builds the instrument set on the given meter.
func NewHostMetrics(meter metric.Meter) (*HostMetrics, error) {
	denied, err := meter.Int64Counter(
		"keelgate.proxy.denied",
		metric.WithDescription("Requests the enforcement proxy denied, by reason"),
		metric.WithUnit("{request}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create denied counter: %w", err)
	}
	return &HostMetrics{denied: denied}, nil
}

func (m *HostMetrics) recordDenied(ctx context.Context, reason string) {
	if m == nil {
		return
	}
	m.denied.Add(ctx, 1, metric.WithAttributes(observability.ProxyDenialReasonKey.String(reason)))
}

// requestAttributor resolves the instance behind a request. *Attributor satisfies it.
type requestAttributor interface {
	Attribute(r *http.Request) (Attribution, error)
}

// instanceTokens yields the platform token of an instance. *identityproxy.InstanceTokens satisfies it.
type instanceTokens interface {
	Token(ctx context.Context, inst agentsclient.Instance) (string, error)
}

// delegationTokens yields the delegation token to attach to a request of an
// instance, or false for none. *identityproxy.DelegationManager satisfies it.
type delegationTokens interface {
	TokenFor(ctx context.Context, inst agentsclient.Instance, path string) (string, bool)
}

// policyDecider evaluates the authz policy of a tenant. *TenantPolicies satisfies it.
type policyDecider interface {
	Decide(ctx context.Context, tenant string, input any) (PolicyVerdict, error)
}

// HostGate runs the attribute, token and decide steps for one request and
// leaves the request carrying the headers the upstream must see. It never
// forwards anything itself.
type HostGate struct {
	attributor  requestAttributor
	tokens      instanceTokens
	delegations delegationTokens // nil attaches no delegation token
	policy      policyDecider
	metrics     *HostMetrics // nil counts nothing
	logger      logging.Logger
}

// NewHostGate wires the gate. delegations and metrics may be nil.
func NewHostGate(attributor requestAttributor, tokens instanceTokens, delegations delegationTokens, policy policyDecider, metrics *HostMetrics, logger logging.Logger) *HostGate {
	return &HostGate{attributor: attributor, tokens: tokens, delegations: delegations, policy: policy, metrics: metrics, logger: logger}
}

// Admitted is a request that passed the gate.
type Admitted struct {
	Instance agentsclient.Instance
}

// hostDenial is one refused request.
type hostDenial struct {
	reason string
	status int
	err    error
}

// Headers the agent must never be able to set towards an upstream: the proxy
// sets the credential itself, and the instance headers are honored by
// identity only from the proxy's own calls.
var stripFromAgent = []string{
	"Authorization",
	"Proxy-Authorization",
	mw.DelegationTokenHeader,
	token.HeaderInstanceID,
	token.HeaderInstanceTenant,
	token.HeaderInstanceAddr,
}

// Admit attributes r and decides it. It returns false after writing the
// denial response itself. On success r.Header carries the platform token and
// the delegation token the proxy attached and nothing the agent sent for
// either. injectToken false is for a destination that takes no token, the
// telemetry collector: the agent's own credential headers are still removed.
func (g *HostGate) Admit(w http.ResponseWriter, r *http.Request, injectToken bool) (Admitted, bool) {
	ctx := r.Context()

	att, err := g.attributor.Attribute(r)
	if err != nil {
		g.deny(w, r, nil, attributionDenial(err))
		return Admitted{}, false
	}
	inst := att.Instance

	for _, name := range stripFromAgent {
		r.Header.Del(name)
	}
	if injectToken {
		tok, tokenErr := g.tokens.Token(ctx, inst)
		if tokenErr != nil {
			g.deny(w, r, &inst, tokenDenial(tokenErr))
			return Admitted{}, false
		}
		r.Header.Set("Authorization", "Bearer "+tok)
		if g.delegations != nil {
			if delegation, ok := g.delegations.TokenFor(ctx, inst, r.URL.Path); ok {
				r.Header.Set(mw.DelegationTokenHeader, delegation)
			}
		}
	}

	decision, err := g.policy.Decide(ctx, inst.TenantID, decisionInput(r, r.Header, att.Remote))
	if err != nil {
		g.deny(w, r, &inst, policyDenial(err))
		return Admitted{}, false
	}
	if !decision.Allow {
		g.deny(w, r, &inst, hostDenial{reason: HostDenyPolicyDenied, status: http.StatusForbidden,
			err: fmt.Errorf("policy denied: %s", decision.Reason)})
		return Admitted{}, false
	}
	return Admitted{Instance: inst}, true
}

func attributionDenial(err error) hostDenial {
	switch {
	case errors.Is(err, ErrRegistryUnavailable):
		return hostDenial{reason: HostDenyRegistryUnavailable, status: http.StatusServiceUnavailable, err: err}
	case errors.Is(err, ErrInstanceUnusable):
		return hostDenial{reason: HostDenyInstanceUnusable, status: http.StatusForbidden, err: err}
	default:
		return hostDenial{reason: HostDenyUnattributed, status: http.StatusForbidden, err: err}
	}
}

// tokenDenial maps a token failure. A refusal by identity is the instance's
// fault. Any other failure is the platform's, and the request is not served.
func tokenDenial(err error) hostDenial {
	if isTokenRefusal(err) {
		return hostDenial{reason: HostDenyTokenRefused, status: http.StatusForbidden, err: err}
	}
	return hostDenial{reason: HostDenyTokenUnavailable, status: http.StatusServiceUnavailable, err: err}
}

// deny logs, counts and answers a refused request. The response names no
// reason beyond its class: what the proxy knows about registrations and
// policy stays with the operator.
func (g *HostGate) deny(w http.ResponseWriter, r *http.Request, inst *agentsclient.Instance, d hostDenial) {
	ctx := r.Context()
	fields := []logging.Field{
		{Key: "reason", Value: d.reason},
		{Key: "method", Value: r.Method},
		{Key: "host", Value: r.Host},
		{Key: "path", Value: r.URL.Path},
		{Key: "remote_addr", Value: r.RemoteAddr},
		{Key: "error", Value: d.err.Error()},
	}
	if inst != nil {
		fields = append(fields,
			logging.Field{Key: "tenant_id", Value: inst.TenantID},
			logging.Field{Key: "instance_id", Value: inst.ID},
			logging.Field{Key: "instance_kind", Value: inst.Kind},
		)
	}
	g.logger.Warn(ctx, "proxy denied a request", fields...)
	g.metrics.recordDenied(ctx, d.reason)

	var apiErr *platformapi.APIError
	if d.status == http.StatusServiceUnavailable {
		apiErr = platformapi.ServiceUnavailableError(platformapi.ErrCodeServiceUnavailable, "request could not be authorized", nil)
	} else {
		apiErr = platformapi.ForbiddenError(platformapi.ErrCodeForbidden, "request denied", nil)
	}
	platformapi.ErrorResponse(ctx, w, g.logger, apiErr, d.err)
}

// PlatformRoute is one platform service an agent calls through the proxy. The
// proxy listens on Port on every tenant network under the network alias
// Alias, and forwards to Upstream on the control network. Upstream must not
// resolve to the alias: on a tenant network the alias is the proxy itself.
type PlatformRoute struct {
	// Alias is the host name the agent dials, such as identity or
	// inference-gateway.
	Alias string
	// Port is the port the agent dials and the proxy listens on.
	Port int
	// Upstream is the service's address on the control network.
	Upstream *url.URL
	// NoToken sends the request on with no platform token, for the telemetry
	// collector. Policy still decides it.
	NoToken bool
	// Paths are the only path prefixes the route serves, each after an optional /run/{id} prefix. Empty serves every path.
	// It keeps an agent away from the rest of a service whose internal callbacks the session-manager needs.
	Paths []string
	// GRPC serves and forwards gRPC: HTTP/2, without TLS where the upstream URL
	// is http.
	GRPC bool
}

// serves reports whether the route forwards the path. It compares the cleaned path, so dot segments cannot leave a prefix.
func (p PlatformRoute) serves(requestPath string) bool {
	if len(p.Paths) == 0 {
		return true
	}
	clean := path.Clean("/" + requestPath)
	if rest, ok := strings.CutPrefix(clean, "/run/"); ok {
		if _, tail, found := strings.Cut(rest, "/"); found {
			clean = "/" + tail
		}
	}
	return slices.ContainsFunc(p.Paths, func(prefix string) bool {
		prefix = strings.TrimSuffix(prefix, "/")
		return clean == prefix || strings.HasPrefix(clean, prefix+"/")
	})
}

// PlatformHandler serves one platform route: it admits the request through
// the gate and forwards it with the injected token.
type PlatformHandler struct {
	gate   *HostGate
	route  PlatformRoute
	proxy  *httputil.ReverseProxy
	logger logging.Logger
}

// NewPlatformHandler builds the handler of a route. transport carries the
// forward leg to the control network.
func NewPlatformHandler(gate *HostGate, route PlatformRoute, transport http.RoundTripper, logger logging.Logger) *PlatformHandler {
	h := &PlatformHandler{gate: gate, route: route, logger: logger}
	flush := time.Duration(-1)
	if route.GRPC {
		// A gRPC refusal is a response of headers only, whose stream must end with them. An early flush would split the two,
		// and the caller would lose the status. ReverseProxy still streams a response that has a body.
		flush = 0
	}
	h.proxy = &httputil.ReverseProxy{
		Transport: transport,
		// Responses stream: model completions and event streams must not buffer.
		FlushInterval: flush,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(route.Upstream)
			// The service sees the authority the agent dialed.
			pr.Out.Host = pr.In.Host
			pr.Out.Header.Del("X-Forwarded-For")
			pr.Out.Header.Del("X-Forwarded-Host")
			pr.Out.Header.Del("X-Forwarded-Proto")
		},
		ErrorHandler: func(rw http.ResponseWriter, req *http.Request, err error) {
			logger.Error(req.Context(), "platform forward failed",
				logging.Field{Key: "alias", Value: route.Alias},
				logging.Field{Key: "error", Value: err.Error()})
			platformapi.ErrorResponse(req.Context(), rw, logger,
				platformapi.ServiceUnavailableError(platformapi.ErrCodeServiceUnavailable, "upstream call failed", nil), err)
		},
	}
	return h
}

// ServeHTTP implements http.Handler.
func (h *PlatformHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A tunnel has no business on a platform listener, and nothing to forward.
	if r.Method == http.MethodConnect {
		h.gate.deny(w, r, nil, hostDenial{reason: HostDenyUnsupportedMethod, status: http.StatusForbidden,
			err: errors.New("CONNECT is not served on a platform listener")})
		return
	}
	// The escaped path: an encoded slash separates nothing for the upstream.
	if !forwardableTarget(r) || !h.route.serves(r.URL.EscapedPath()) {
		h.gate.deny(w, r, nil, hostDenial{reason: HostDenyPathNotServed, status: http.StatusForbidden,
			err: fmt.Errorf("the platform route %q does not serve this path to an instance", h.route.Alias)})
		return
	}
	// The Host header is the agent's to choose, and policy reads it: the ingress
	// policy lets the console's host through without a grant. The route's own
	// authority is what the request is for.
	r.Host = fmt.Sprintf("%s:%d", h.route.Alias, h.route.Port)
	if _, ok := h.gate.Admit(w, r, !h.route.NoToken); !ok {
		return
	}
	h.proxy.ServeHTTP(w, r)
}

// NewGRPCTransport returns the forward leg of a gRPC route. It speaks HTTP/2 only.
func NewGRPCTransport() *http.Transport {
	t := &http.Transport{Protocols: new(http.Protocols), IdleConnTimeout: 90 * time.Second}
	t.Protocols.SetHTTP2(true)
	t.Protocols.SetUnencryptedHTTP2(true)
	return t
}

// GRPCListenerProtocols are the protocols of a gRPC route's listener. HTTP/1
// stays on so that a caller with the wrong protocol gets an answer.
func GRPCListenerProtocols() *http.Protocols {
	p := new(http.Protocols)
	p.SetHTTP1(true)
	p.SetUnencryptedHTTP2(true)
	return p
}

// HostConnectHandler fronts the CONNECT pipeline for an external destination:
// the gate attributes the caller, injects its platform token and evaluates
// the egress posture, then hands the tunnel to next, the existing chain of
// auth middleware, the CONNECT handler and the credential broker.
type HostConnectHandler struct {
	gate *HostGate
	next http.Handler
}

// NewHostConnectHandler wires the gate in front of next.
func NewHostConnectHandler(gate *HostGate, next http.Handler) *HostConnectHandler {
	return &HostConnectHandler{gate: gate, next: next}
}

// ServeHTTP implements http.Handler.
func (h *HostConnectHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// next refuses every verb but CONNECT, and refuses a request that carries
	// no claims, so a non-CONNECT request is not attributed here.
	if r.Method != http.MethodConnect {
		h.next.ServeHTTP(w, r)
		return
	}
	if _, ok := h.gate.Admit(w, r, true); !ok {
		return
	}
	h.next.ServeHTTP(w, r)
}

// HostConfig is the listener layout of the proxy in host mode.
type HostConfig struct {
	// Routes are the platform services agents call, one listener each.
	Routes []PlatformRoute
}

// Validate checks the layout: every route needs an alias, a port and an
// absolute upstream that does not point back at its own alias, and no two
// routes may share a port.
func (c HostConfig) Validate() error {
	ports := make(map[int]string, len(c.Routes))
	for _, route := range c.Routes {
		switch {
		case route.Alias == "" || route.Port <= 0 || route.Port > 65535:
			return fmt.Errorf("platform route %q: alias and a port are required", route.Alias)
		case route.Upstream == nil || route.Upstream.Scheme == "" || route.Upstream.Host == "":
			return fmt.Errorf("platform route %q: an absolute upstream is required", route.Alias)
		case strings.EqualFold(route.Upstream.Hostname(), route.Alias):
			return fmt.Errorf("platform route %q: the upstream resolves to the alias, which is the proxy itself on a tenant network", route.Alias)
		}
		if other, taken := ports[route.Port]; taken {
			return fmt.Errorf("platform routes %q and %q share port %d", other, route.Alias, route.Port)
		}
		ports[route.Port] = route.Alias
	}
	return nil
}

// isTokenRefusal reports whether the token failure is identity refusing the instance.
func isTokenRefusal(err error) bool {
	return errors.Is(err, identityclient.ErrExchangeRefused)
}

// policyDenial maps a failed evaluation. A tenant with no policy bundle is
// denied outright: it is allowed nothing. Any other failure is the proxy's own,
// and the request is not served.
func policyDenial(err error) hostDenial {
	if errors.Is(err, ErrNoTenantPolicy) {
		return hostDenial{reason: HostDenyPolicyDenied, status: http.StatusForbidden, err: err}
	}
	return hostDenial{reason: HostDenyPolicyUnavailable, status: http.StatusServiceUnavailable, err: err}
}
