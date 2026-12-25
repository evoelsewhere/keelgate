package egressgw

import (
	"context"
	"net/http"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
)

// checkTimeout bounds one check. It ends before the caller's client gives up.
const checkTimeout = 12 * time.Second

type checkRequest struct {
	TenantID string `json:"tenant_id"`
}

// handleCheck uses a connection once and says what the upstream answered. It serves keelgate-agents alone, and never
// returns a credential or a text of the upstream.
func (c *MintController) handleCheck(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if callerOf(r) != keelgateAgentsCaller {
		api.ErrorResponse(ctx, w, c.logger,
			api.ForbiddenError(api.ErrCodeForbidden, "the caller may not check a connection", nil), nil)
		return
	}
	var req checkRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	conn := c.connectionOf(w, r, req.TenantID)
	if conn == nil {
		return
	}
	checker, err := c.checker(conn)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger,
			api.ConflictError(api.ErrCodeConflict, "connection cannot be checked", nil), err)
		return
	}
	checkCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	result, err := checker.Check(checkCtx)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger,
			api.InternalError(api.ErrCodeInternalError, "failed to check the connection", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, result)
}

func (c *MintController) checker(conn *credentials.Connection) (credentials.Checker, error) {
	adapter, ok := c.registry.Lookup(conn.Adapter)
	if !ok {
		return nil, credentials.ErrUnsupportedAdapter
	}
	connector, err := adapter.Open(*conn)
	if err != nil {
		return nil, err
	}
	checker, ok := connector.(credentials.Checker)
	if !ok {
		return nil, errNoCheck
	}
	return checker, nil
}
