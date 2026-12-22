package policygw

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	platformapi "github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

// The authorization API refuses a revoked token, in the header and in the body.
func TestAuthorizationAPI_RefusesARevokedToken(t *testing.T) {
	s := tokentest.NewSigner(t)
	log := logging.NewLoggerWithOutput(io.Discard)
	mount := func(list tokentest.RevocationList) *platformapi.Mux {
		mux := platformapi.NewMux(context.Background(), log)
		NewController(NewService(&scopedEvaluator{}, log), s.Verifier, list, log).Boot(mux)
		return mux
	}

	t.Run("scopes", func(t *testing.T) {
		s.CheckRevocation(t, http.MethodGet, "/scopes", func(list tokentest.RevocationList) http.Handler {
			return mount(list)
		})
	})

	for path, request := range map[string]func(bearer string) any{
		"/check": func(bearer string) any {
			return CheckRequest{Token: bearer, Resource: CheckResource{Type: "agents", PathSegments: []string{"types"}}, Action: "read"}
		},
		"/query": func(bearer string) any {
			return QueryRequest{Token: bearer, ResourceType: "agents", Action: "read"}
		},
	} {
		t.Run(path, func(t *testing.T) {
			body, err := json.Marshal(request(s.Person(t, "jti-revoked", "acme")))
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mount(tokentest.Blocklist{"jti-revoked": true}).ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401 (body: %s)", rec.Code, rec.Body)
			}
		})
	}
}
