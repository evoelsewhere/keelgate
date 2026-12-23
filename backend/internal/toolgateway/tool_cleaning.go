package toolgateway

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// maxToolNameBytes is the longest tool name that is stored. The name is part of
// the catalog's primary key and of the tool's scope, and an index cannot hold an
// entry of any size.
const maxToolNameBytes = 256

// cleanTools makes what a server offers storable. A server's text reaches the
// catalog of its tenant and a scope registration that covers every server, and
// the database refuses a NUL character, so one bad tool would stop both. NUL is
// removed from descriptions, input schemas and requires, and half a surrogate
// pair in a schema is replaced. A tool that still
// cannot be stored, or that repeats an earlier name, is left out with a warning.
func cleanTools(ctx context.Context, logger logging.Logger, srv Server, tools []Tool) []Tool {
	seen := make(map[string]bool, len(tools))
	kept := make([]Tool, 0, len(tools))
	for _, t := range tools {
		schema := api.StorableJSON(t.InputSchema)
		var why string
		switch {
		case strings.ContainsRune(t.Name, 0):
			why = "its name holds a NUL character"
		case len(t.Name) > maxToolNameBytes:
			why = "its name is too long"
		case seen[t.Name]:
			why = "its name repeats an earlier tool"
		case len(schema) > 0 && !json.Valid(schema):
			why = "its input schema is not valid JSON"
		}
		if why != "" {
			logger.Warn(ctx, "MCP tool left out: "+why,
				logging.Field{Key: "server", Value: srv.Name},
				logging.Field{Key: "tenant_id", Value: srv.TenantID},
				logging.Field{Key: "tool", Value: t.Name})
			continue
		}
		seen[t.Name] = true
		t.Description = withoutNUL(t.Description)
		t.InputSchema = schema
		if t.RequiresScopes != nil {
			requires := make([]string, len(t.RequiresScopes))
			for n, scope := range t.RequiresScopes {
				requires[n] = withoutNUL(scope)
			}
			t.RequiresScopes = requires
		}
		kept = append(kept, t)
	}
	return kept
}

func withoutNUL(s string) string { return strings.ReplaceAll(s, "\x00", "") }
