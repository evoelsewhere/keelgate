package inferencegw

import (
	"context"

	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
)

// runIDFromContext is the run a call is recorded and limited under. A sandbox's
// identity and a delegation name their run, and outrank the address the caller
// chose. The mechanism is shared with the MCP tool-gateway, in
// internal/platform/middleware.
func runIDFromContext(ctx context.Context) string { return mw.ActingRunID(ctx) }
