package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/routes"
)

// knownVocab reports every scope as present, so a tenant registration passes
// the vocabulary check.
type knownVocab struct{ idempotentVocab }

func (knownVocab) Exists(context.Context, string) (bool, error) { return true, nil }

const serviceSubject = "grader:example"

var registeredRoutes = []routes.RouteScope{{PathPrefix: "/v1/thing", Method: "GET", RequiredScope: "thing:read"}}

// newRoutesController returns a controller over an empty route table.
func newRoutesController() *Controller {
	s := &Service{
		vocabRepo:  knownVocab{},
		routeStore: routes.NewStore(),
		logger:     logging.NewLoggerWithOutput(io.Discard),
		rebuild:    &countingKicker{},
		routeRepo:  newFakeRouteRepo(),
	}
	return &Controller{svc: s, logger: s.logger}
}

func TestHandleRegisterRoutes_CallerService(t *testing.T) {
	system := func(name string) *token.PlatformClaims {
		return &token.PlatformClaims{
			RegisteredClaims: jwt.RegisteredClaims{Subject: "system:" + name},
			Keelgate:         token.KeelgateClaims{PrincipalType: token.PrincipalTypeSystem, DisplayName: name},
		}
	}
	service := &token.PlatformClaims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: serviceSubject},
		Keelgate:         token.KeelgateClaims{PrincipalType: token.PrincipalTypeService, TenantID: "example", DisplayName: "billing"},
	}
	unnamedSystem := &token.PlatformClaims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "keelgate-identity-service"},
		Keelgate:         token.KeelgateClaims{PrincipalType: token.PrincipalTypeSystem},
	}

	declared := []routes.ScopeDeclaration{{Scope: "thing:read", ResourceType: "thing", Action: "read"}}

	tests := []struct {
		name    string
		claims  *token.PlatformClaims
		service string
		scopes  []routes.ScopeDeclaration
		want    int
	}{
		{"system registers its own service", system("inference-gateway"), "inference-gateway", nil, http.StatusNoContent},
		{"system registers another service", system("keelgate-agents"), "inference-gateway", nil, http.StatusForbidden},
		{"system token without a component name", unnamedSystem, "inference-gateway", nil, http.StatusForbidden},
		{"service registers its own identity", service, serviceSubject, nil, http.StatusNoContent},
		{"service registers another service", service, "inference-gateway", nil, http.StatusForbidden},
		{"service declares a scope", service, serviceSubject, declared, http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newRoutesController()
			body, _ := json.Marshal(registerRoutesRequest{Service: tt.service, Routes: registeredRoutes, Scopes: tt.scopes, SkipPrune: true})
			req := httptest.NewRequest(http.MethodPost, "/policy/routes/register", bytes.NewReader(body))
			req = req.WithContext(token.WithClaims(req.Context(), tt.claims))
			rec := httptest.NewRecorder()

			c.handleRegisterRoutes(rec, req)

			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}
