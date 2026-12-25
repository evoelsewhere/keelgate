package api

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/ticketlimit"
)

// memoryTicketLimits keeps the limits by tenant.
type memoryTicketLimits map[string]*ticketlimit.Limit

func (m memoryTicketLimits) Get(_ context.Context, tenantID string) (*ticketlimit.Limit, error) {
	if l, ok := m[tenantID]; ok {
		return l, nil
	}
	return nil, ticketlimit.ErrNotFound
}

func (m memoryTicketLimits) Set(_ context.Context, tenantID string, limitUSD float64, source string) (*ticketlimit.Limit, error) {
	if l, ok := m[tenantID]; ok && l.Source == declarative.SourceDeclared && source == declarative.SourceAPI {
		return nil, declarative.ErrManagedByResource
	}
	m[tenantID] = &ticketlimit.Limit{TenantID: tenantID, LimitUSD: limitUSD, Source: source}
	return m[tenantID], nil
}

func (m memoryTicketLimits) Delete(_ context.Context, tenantID, source string) error {
	if l, ok := m[tenantID]; !ok || l.Source != source {
		return ticketlimit.ErrNotFound
	}
	delete(m, tenantID)
	return nil
}

func (m memoryTicketLimits) ListDeclared(context.Context) ([]*ticketlimit.Limit, error) {
	return slices.DeleteFunc(slices.Collect(maps.Values(m)), func(l *ticketlimit.Limit) bool { return l.Source != declarative.SourceDeclared }), nil
}

func TestTicketLimitRoutes(t *testing.T) {
	logger := logging.NewLoggerWithOutput(io.Discard)
	for _, tc := range []struct {
		name, method, body string
		limits             memoryTicketLimits
		declared           map[string]float64
		want               int
		left               float64
	}{
		{name: "none yet", method: http.MethodGet, want: http.StatusNotFound},
		{name: "set", method: http.MethodPut, body: `{"limit_usd":20}`, want: http.StatusOK, left: 20},
		{name: "changed", method: http.MethodPut, body: `{"limit_usd":0.5}`, limits: memoryTicketLimits{"t1": {LimitUSD: 20, Source: "api"}}, want: http.StatusOK, left: 0.5},
		{name: "zero", method: http.MethodPut, body: `{"limit_usd":0}`, want: http.StatusBadRequest},
		{name: "below zero", method: http.MethodPut, body: `{"limit_usd":-1}`, want: http.StatusBadRequest},
		{name: "too large", method: http.MethodPut, body: `{"limit_usd":1000001}`, want: http.StatusBadRequest},
		{name: "removed", method: http.MethodDelete, limits: memoryTicketLimits{"t1": {LimitUSD: 20, Source: "api"}}, want: http.StatusNoContent},
		{name: "none to remove", method: http.MethodDelete, want: http.StatusNotFound},
		{name: "set while a file sets it", method: http.MethodPut, body: `{"limit_usd":20}`, declared: map[string]float64{"t1": 5}, want: http.StatusConflict},
		{name: "removed while a file sets it", method: http.MethodDelete, declared: map[string]float64{"t1": 5}, want: http.StatusConflict},
		{name: "set before the file's removal is synced", method: http.MethodPut, body: `{"limit_usd":20}`, limits: memoryTicketLimits{"t1": {LimitUSD: 5, Source: "declared"}}, want: http.StatusConflict, left: 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.limits == nil {
				tc.limits = memoryTicketLimits{}
			}
			tc.limits["t2"] = &ticketlimit.Limit{LimitUSD: 99, Source: "api"}
			c := &Controller{svc: &Service{ticketLimits: tc.limits, logger: logger}, logger: logger, registry: fakeRegistry{tickets: tc.declared}}
			human := &token.PlatformClaims{Keelgate: token.KeelgateClaims{PrincipalType: token.PrincipalTypeHuman, TenantID: "t1"}}
			req := httptest.NewRequest(tc.method, "/ticket-limit?tenant_id=t2", strings.NewReader(tc.body))
			w := httptest.NewRecorder()
			map[string]http.HandlerFunc{http.MethodGet: c.handleGetTicketLimit, http.MethodPut: c.handlePutTicketLimit, http.MethodDelete: c.handleDeleteTicketLimit}[tc.method](
				w, req.WithContext(token.WithClaims(req.Context(), human)))
			if w.Code != tc.want {
				t.Errorf("status = %d, want %d: %s", w.Code, tc.want, w.Body)
			}
			left := 0.0
			if l := tc.limits["t1"]; l != nil {
				left = l.LimitUSD
			}
			if left != tc.left || tc.limits["t2"].LimitUSD != 99 {
				t.Errorf("limit = %v, of the other tenant %v; want %v and 99", left, tc.limits["t2"].LimitUSD, tc.left)
			}
		})
	}
}

func TestSyncTicketLimits(t *testing.T) {
	limits := memoryTicketLimits{
		"same": {TenantID: "same", LimitUSD: 5, Source: "declared"}, "changed": {TenantID: "changed", LimitUSD: 5, Source: "declared"},
		"dropped": {TenantID: "dropped", LimitUSD: 5, Source: "declared"}, "suspended": {TenantID: "suspended", LimitUSD: 5, Source: "declared"},
		"console": {TenantID: "console", LimitUSD: 5, Source: "api"}, "taken": {TenantID: "taken", LimitUSD: 5, Source: "api"},
		"invalid": {TenantID: "invalid", LimitUSD: 5, Source: "declared"},
	}
	registry := budgetRegistryFake{ids: []string{"same", "changed", "dropped", "console", "taken", "invalid", "new"},
		tickets: map[string]float64{"same": 5, "changed": 7, "taken": 9, "invalid": -1, "new": 3}}
	svc := &Service{ticketLimits: limits, logger: logging.NewLoggerWithOutput(io.Discard)}
	if err := svc.syncTicketLimits(context.Background(), registry); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for id, l := range limits {
		got[id] = l.Source
	}
	want := map[string]string{"same": "declared", "changed": "declared", "suspended": "declared", "console": "api", "taken": "declared", "invalid": "declared", "new": "declared"}
	if !maps.Equal(got, want) || limits["changed"].LimitUSD != 7 || limits["taken"].LimitUSD != 9 || limits["invalid"].LimitUSD != 5 {
		t.Errorf("limits = %v, want %v", got, want)
	}
	registry.err, registry.tickets = io.ErrUnexpectedEOF, nil
	if err := svc.syncTicketLimits(context.Background(), registry); err == nil || len(limits) != len(want) {
		t.Errorf("an unreadable registry: %v, %d limits left", err, len(limits))
	}
}
