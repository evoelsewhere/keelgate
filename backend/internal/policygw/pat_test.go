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

// A personal access token in the body of a check is read as it was issued.
func TestCheck_PersonalAccessTokenInTheBody(t *testing.T) {
	s := tokentest.NewSigner(t)
	log := logging.NewLoggerWithOutput(io.Discard)
	mux := platformapi.NewMux(context.Background(), log)
	NewController(NewService(&scopedEvaluator{}, log), s.Verifier, tokentest.Blocklist{}, log).Boot(mux)

	body, err := json.Marshal(CheckRequest{Token: s.PAT(t, "pat-1", "acme"), Resource: CheckResource{Type: "agents", PathSegments: []string{"types"}}, Action: "read"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/check", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (body: %s)", w.Code, w.Body)
	}
}
