package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/vocabulary"
)

type listedScopes struct {
	vocabulary.Repository
	scopes []string
}

func (v listedScopes) Exists(_ context.Context, scope string) (bool, error) {
	return slices.Contains(v.scopes, scope), nil
}

// It answers by the rules of a grant, which take some scopes by their shape.
func TestCheckGrantScopes_NamesWhatAGrantIsRefusedFor(t *testing.T) {
	svc := &Service{
		vocabRepo: listedScopes{scopes: []string{"mcp:x:read:use", "connection:gh:issues:write"}},
		logger:    logging.NewLoggerWithOutput(io.Discard),
	}
	c := &Controller{svc: svc, logger: svc.logger}
	body := `{"scopes":["mcp:x:read:use","mcp:x:gone:use","connection:gh:issues:app:write","connection:gh:nothing:app:write","egress:example.com:connect"]}`
	req := httptest.NewRequest(http.MethodPost, "/grants/check", strings.NewReader(body))
	claims := &token.PlatformClaims{Keelgate: token.KeelgateClaims{PrincipalType: token.PrincipalTypeSystem}}
	w := httptest.NewRecorder()

	c.handleCheckGrantScopes(w, req.WithContext(token.WithClaims(req.Context(), claims)))

	want := `{"unknown":["mcp:x:gone:use","connection:gh:nothing:app:write"]}`
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != want {
		t.Errorf("answer = %d %s, want %s", w.Code, w.Body, want)
	}
}
