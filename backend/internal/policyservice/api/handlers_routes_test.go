package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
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

// pruneVocab records what a prune was asked to leave.
type pruneVocab struct {
	orphanVocab
	prunes [][]string
}

func (v *pruneVocab) DeleteOrphans(_ context.Context, _ string, _, keepPrefixes []string, _ func(context.Context, string) error) ([]string, error) {
	v.prunes = append(v.prunes, keepPrefixes)
	return nil, nil
}

// prune_except asks for the prune beside skip_prune, which holds back a policy
// service that does not know the field.
func TestHandleRegisterRoutes_Prune(t *testing.T) {
	for _, tc := range []struct {
		body string
		want [][]string
	}{
		{`{}`, [][]string{nil}},
		{`{"skip_prune":true}`, nil},
		{`{"skip_prune":true,"prune_except":["thing:a:"]}`, [][]string{{"thing:a:"}}},
	} {
		c := newRoutesController()
		vocab := &pruneVocab{}
		c.svc.vocabRepo = vocab
		var fields map[string]any
		if err := json.Unmarshal([]byte(tc.body), &fields); err != nil {
			t.Fatal(err)
		}
		fields["service"] = "egress-gateway"
		fields["scopes"] = []routes.ScopeDeclaration{{Scope: "thing:read", ResourceType: "thing", Action: "read"}}
		body, _ := json.Marshal(fields)
		req := httptest.NewRequest(http.MethodPost, "/policy/routes/register", bytes.NewReader(body))
		req = req.WithContext(token.WithClaims(req.Context(), &token.PlatformClaims{
			RegisteredClaims: jwt.RegisteredClaims{Subject: "system:egress-gateway"},
			Keelgate:         token.KeelgateClaims{PrincipalType: token.PrincipalTypeSystem, DisplayName: "egress-gateway"},
		}))
		rec := httptest.NewRecorder()

		c.handleRegisterRoutes(rec, req)

		if rec.Code != http.StatusNoContent || !reflect.DeepEqual(vocab.prunes, tc.want) {
			t.Errorf("%s: status %d, prunes %v, want %v", tc.body, rec.Code, vocab.prunes, tc.want)
		}
	}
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
