package egressgw

import (
	"io"
	"net/http"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

func TestConnectionRoutes_RefuseARevokedToken(t *testing.T) {
	s := tokentest.NewSigner(t)
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})

	s.CheckRevocation(t, http.MethodGet, "/connections", func(list tokentest.RevocationList) http.Handler {
		return NewConnectionsReadController(nil, nil, nil, s.Verifier, list, logging.NewLoggerWithOutput(io.Discard)).Middleware()(ok)
	})
}
