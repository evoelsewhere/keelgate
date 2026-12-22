package agents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
)

// Instance kinds and states of the runtime registry
// (docs/adr/2026-12-15-docker-runtime.md, Decision 3). The values are the
// wire values of the runtime_instances table.
const (
	InstanceKindPool    = "pool"
	InstanceKindAgent   = "agent"
	InstanceKindSandbox = "sandbox"

	InstanceStateCreating = "creating"
	InstanceStateReady    = "ready"
	InstanceStateBound    = "bound"
	InstanceStateDraining = "draining"
	InstanceStateLost     = "lost"
)

var (
	// ErrInstanceNotFound is returned when the registry holds no live instance
	// at the address: the address belongs to no runtime container of the tenant.
	ErrInstanceNotFound = errors.New("no runtime instance at the address")
	// ErrNoTokenSource is returned when LookupInstance runs on a client built
	// without WithTokenSource.
	ErrNoTokenSource = errors.New("agents client has no token source")
)

// Instance is the registry's answer for one runtime container.
type Instance struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenant_id"`
	Kind        string `json:"kind"`
	AgentTypeID string `json:"agent_type_id"`
	RunID       string `json:"run_id"`
	Addr        string `json:"addr"`
	State       string `json:"state"`
	// Generation is bumped by every bind, so a holder of a cached answer
	// knows the answer changed.
	Generation int64 `json:"generation"`
}

// Usable reports whether the instance may call platform services: it holds an
// identity (an agent or a sandbox, never an unbound pool container) and it has
// not been lost or is still being created.
func (i Instance) Usable() bool {
	if i.Kind != InstanceKindAgent && i.Kind != InstanceKindSandbox {
		return false
	}
	switch i.State {
	case InstanceStateReady, InstanceStateBound, InstanceStateDraining:
		return true
	}
	return false
}

// LookupInstance asks the controller which runtime instance holds addr on the
// tenant's network: GET /internal/runtime/instances?tenant=<id>&addr=<ip>. The
// call is made as the component the token source names. An address with no
// live instance is ErrInstanceNotFound.
func (c *Client) LookupInstance(ctx context.Context, tenant string, addr netip.Addr) (Instance, error) {
	if c.tokens == nil {
		return Instance{}, ErrNoTokenSource
	}
	bearer, err := c.tokens(ctx)
	if err != nil {
		return Instance{}, fmt.Errorf("component token for the instance lookup: %w", err)
	}
	header := httpclient.BearerHeader(bearer)

	_, span, resp, err := c.Do(ctx, httpclient.Request{
		Method:  http.MethodGet,
		BaseURL: c.baseURL,
		Path:    "/internal/runtime/instances",
		Query:   url.Values{"tenant": {tenant}, "addr": {addr.String()}},
		Header:  header,
	})
	defer span.End()
	if err != nil {
		return Instance{}, fmt.Errorf("instance lookup call: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		var out Instance
		if err := c.DecodeJSON(span, resp, &out); err != nil {
			return Instance{}, fmt.Errorf("decode instance response: %w", err)
		}
		if out.ID == "" {
			return Instance{}, c.RecordError(span, ErrInstanceNotFound)
		}
		return out, nil
	case http.StatusNotFound:
		return Instance{}, c.HandleErrorResponse(span, resp, ErrInstanceNotFound)
	case http.StatusUnauthorized, http.StatusForbidden:
		return Instance{}, c.HandleErrorResponse(span, resp, ErrForbidden)
	default:
		return Instance{}, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
	}
}
