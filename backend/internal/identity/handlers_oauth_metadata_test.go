package identity

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func TestAuthorizationServerMetadataHosts(t *testing.T) {
	for _, tc := range []struct {
		name, console, host, wantAuthorize string
	}{
		{"no setting", "", "api.example.com", "https://example.com/mcp/authorize"},
		{"default install", "https://example.com", "api.example.com", "https://example.com/mcp/authorize"},
		{"custom API host", "https://console.example.com", "gateway.example.net", "https://console.example.com/mcp/authorize"},
		{"custom API host with port", "https://console.example.com", "gateway.example.net:8443", "https://console.example.com:8443/mcp/authorize"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewController(nil, nil, nil, "", logging.NewLoggerWithOutput(io.Discard)).WithConsoleURL(tc.console)
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set("X-Forwarded-Proto", "https")
			r.Header.Set("X-Forwarded-Host", tc.host)
			w := httptest.NewRecorder()
			c.handleAuthorizationServerMetadata(w, r)

			var meta authorizationServerMetadata
			if err := json.NewDecoder(w.Body).Decode(&meta); err != nil {
				t.Fatal(err)
			}
			if meta.AuthorizationEndpoint != tc.wantAuthorize {
				t.Errorf("authorization_endpoint = %q, want %q", meta.AuthorizationEndpoint, tc.wantAuthorize)
			}
			if want := "https://" + tc.host; meta.Issuer != want {
				t.Errorf("issuer = %q, want %q", meta.Issuer, want)
			}
		})
	}
}
