package inferencegw

import (
	"context"

	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
)

// Run identity extraction lives in internal/platform/middleware (StripRunPrefix
// + RunIDFromContext) so the inference gateway and the MCP tool-gateway share
// one strip-and-context mechanism. This shim keeps the gateway's internal call
// sites unchanged.
func runIDFromContext(ctx context.Context) string { return mw.RunIDFromContext(ctx) }
