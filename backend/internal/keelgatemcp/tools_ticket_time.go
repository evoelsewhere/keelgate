package keelgatemcp

import (
	"context"
	"encoding/json"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/keelgatejson"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type ticketTimeArgs struct {
	TicketID string `json:"ticket_id" jsonschema:"the id of a ticket from runs.tickets"`
}

// registerTicketTimeTool wires where the time of a ticket went.
func registerTicketTimeTool(srv *sdk.Server, b Backends, jc *keelgatejson.Client) {
	base := b.Agents + "/api/v1"

	forward(srv, "runs.ticket_time",
		"Split the time of a ticket, from its first run to the end of its last one: working, starting, queued, open_idle (a run "+
			"was open without work, which does not say that it waited for a person), unknown, and between_runs, which add up to "+
			"wall_ms. agents says how many times each worked on it, where running a failed run again is no new time. flags names "+
			"what stands out: agent_came_back (3 times or more) and mostly_between_runs. Only runs the caller may read count, and "+
			"others_hidden says that there are others.",
		func(ctx context.Context, a ticketTimeArgs) (json.RawMessage, error) {
			if err := given("ticket_id", a.TicketID); err != nil {
				return nil, err
			}
			return jc.Get(ctx, caller(ctx), base, "/runs/tickets/{ticketID}/time", nil, a.TicketID)
		})
}
