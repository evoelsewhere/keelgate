package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	platformapi "github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/ticketlimit"
)

// maxTicketLimitUSD bounds a ticket limit. A larger one is a typing mistake.
const maxTicketLimitUSD = 1_000_000

// ticketLimitStore keeps the ticket limits.
type ticketLimitStore interface {
	Get(ctx context.Context, tenantID string) (*ticketlimit.Limit, error)
	Set(ctx context.Context, tenantID string, limitUSD float64, source string) (*ticketlimit.Limit, error)
	Delete(ctx context.Context, tenantID, source string) error
	ListDeclared(ctx context.Context) ([]*ticketlimit.Limit, error)
}

// ticketLimitRequest is the request body for PUT /policy/ticket-limit.
type ticketLimitRequest struct {
	LimitUSD float64 `json:"limit_usd"`
}

// validTicketLimit checks a ticket limit of the API and of a file.
func validTicketLimit(limitUSD float64) *platformapi.APIError {
	if limitUSD <= 0 || limitUSD > maxTicketLimitUSD {
		return platformapi.ValidationError(platformapi.ErrCodeInvalidField, "limit_usd must be above zero and at most 1000000", nil)
	}
	return nil
}

// ticketLimitTenant is the tenant of the caller's token. ok is false once the request is answered.
func (c *Controller) ticketLimitTenant(w http.ResponseWriter, r *http.Request) (tenantID string, ok bool) {
	claims, ok := c.claimsFromContext(w, r)
	if !ok {
		return "", false
	}
	return c.resolveTenantID(w, r, claims, "")
}

// writableTicketLimit is ticketLimitTenant for a write: not by an agent for a person, nor while a file sets the limit.
func (c *Controller) writableTicketLimit(w http.ResponseWriter, r *http.Request) (tenantID string, ok bool) {
	ctx := r.Context()
	if c.refuseDelegated(ctx, w) {
		return "", false
	}
	if tenantID, ok = c.ticketLimitTenant(w, r); !ok {
		return "", false
	}
	if _, declared := c.registry.TicketLimit(tenantID); declared {
		return "", !declarative.WriteRefusal(ctx, w, c.logger, declarative.ErrManagedByResource)
	}
	return tenantID, true
}

func (c *Controller) ticketLimitError(ctx context.Context, w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ticketlimit.ErrNotFound):
		platformapi.ErrorResponse(ctx, w, c.logger,
			platformapi.NotFoundError(platformapi.ErrCodeResourceNotFound, "no ticket limit configured", nil), nil)
	case declarative.WriteRefusal(ctx, w, c.logger, err):
	default:
		platformapi.ErrorResponse(ctx, w, c.logger,
			platformapi.InternalError(platformapi.ErrCodeDatabaseError, "ticket limit operation failed", nil), err)
	}
}

// handleGetTicketLimit handles GET /policy/ticket-limit. It answers 404 when the tenant has none.
func (c *Controller) handleGetTicketLimit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID, ok := c.ticketLimitTenant(w, r)
	if !ok {
		return
	}
	limit, err := c.svc.ticketLimits.Get(ctx, tenantID)
	if err != nil {
		c.ticketLimitError(ctx, w, err)
		return
	}
	platformapi.JSON(ctx, w, c.logger, http.StatusOK, limit)
}

// handlePutTicketLimit handles PUT /policy/ticket-limit.
func (c *Controller) handlePutTicketLimit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID, ok := c.writableTicketLimit(w, r)
	if !ok {
		return
	}
	var req ticketLimitRequest
	if !platformapi.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	if apiErr := validTicketLimit(req.LimitUSD); apiErr != nil {
		platformapi.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	limit, err := c.svc.ticketLimits.Set(ctx, tenantID, req.LimitUSD, declarative.SourceAPI)
	if err != nil {
		c.ticketLimitError(ctx, w, err)
		return
	}
	platformapi.JSON(ctx, w, c.logger, http.StatusOK, limit)
}

// handleDeleteTicketLimit handles DELETE /policy/ticket-limit.
func (c *Controller) handleDeleteTicketLimit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID, ok := c.writableTicketLimit(w, r)
	if !ok {
		return
	}
	if err := c.svc.ticketLimits.Delete(ctx, tenantID, declarative.SourceAPI); err != nil {
		c.ticketLimitError(ctx, w, err)
		return
	}
	platformapi.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}

// syncTicketLimits makes the declared ticket limits match the registry, as syncTenantBudgets does for the budgets.
func (s *Service) syncTicketLimits(ctx context.Context, registry budgetRegistry) error {
	if err := registry.Err(); err != nil {
		return fmt.Errorf("read tenant registry: %w", err)
	}
	rows, err := s.ticketLimits.ListDeclared(ctx)
	if err != nil {
		return err
	}
	stored := make(map[string]float64, len(rows))
	for _, row := range rows {
		stored[row.TenantID] = row.LimitUSD
	}
	for _, tenantID := range registry.TenantIDs() {
		limit, declared := registry.TicketLimit(tenantID)
		had, exists := stored[tenantID]
		switch {
		case !declared && exists:
			err = s.ticketLimits.Delete(ctx, tenantID, declarative.SourceDeclared)
			if errors.Is(err, ticketlimit.ErrNotFound) {
				err = nil
			}
		case !declared || exists && had == limit:
		case validTicketLimit(limit) != nil:
			s.logger.Warn(ctx, "ticket limit in the registry is invalid", logging.Field{Key: "tenant_id", Value: tenantID})
		default:
			_, err = s.ticketLimits.Set(ctx, tenantID, limit, declarative.SourceDeclared)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
