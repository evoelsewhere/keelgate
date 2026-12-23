package agents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// The settings a tenant's agents take when they set none of their own.

// AgentDefaults are a tenant's defaults. A tenant that saved none uses what its repositories bring.
type AgentDefaults struct {
	RepositoryContent bool       `json:"repository_content"`
	UpdatedBy         string     `json:"updated_by,omitempty"`
	UpdatedByName     string     `json:"updated_by_name,omitempty"`
	UpdatedAt         *time.Time `json:"updated_at,omitempty"`
}

// agentDefaultsStore reads and writes a tenant's defaults. The Postgres repository implements it.
type agentDefaultsStore interface {
	GetAgentDefaults(ctx context.Context, tenantID string) (AgentDefaults, error)
	PutAgentDefaults(ctx context.Context, tenantID string, d AgentDefaults) error
}

// AgentDefaultsService serves the tenant's defaults.
type AgentDefaultsService struct {
	store     agentDefaultsStore
	authz     *Authz
	authoring authoringSwitch
}

// NewAgentDefaultsService creates the service.
func NewAgentDefaultsService(store agentDefaultsStore, authz *Authz, authoring authoringSwitch) *AgentDefaultsService {
	return &AgentDefaultsService{store: store, authz: authz, authoring: authoring}
}

// Get returns the caller's tenant's defaults.
func (s *AgentDefaultsService) Get(ctx context.Context) (AgentDefaults, error) {
	if err := s.authz.checkAgentDefaults(ctx, "read"); err != nil {
		return AgentDefaults{}, err
	}
	return s.store.GetAgentDefaults(ctx, tenantFromContext(ctx))
}

// Put saves them. A tenant locked to its files refuses.
func (s *AgentDefaultsService) Put(ctx context.Context, repositoryContent bool) (AgentDefaults, error) {
	if err := s.authz.checkAgentDefaults(ctx, "write"); err != nil {
		return AgentDefaults{}, err
	}
	tenantID := tenantFromContext(ctx)
	if err := refuseAPIWrite(ctx, s.authoring, tenantID, declarative.SourceAPI); err != nil {
		return AgentDefaults{}, err
	}
	now := time.Now().UTC()
	d := AgentDefaults{RepositoryContent: repositoryContent, UpdatedAt: &now}
	if claims, ok := token.ClaimsFromContext(ctx); ok && claims != nil {
		d.UpdatedBy, d.UpdatedByName = claims.Subject, events.PrincipalNameOf(claims)
	}
	if err := s.store.PutAgentDefaults(ctx, tenantID, d); err != nil {
		return AgentDefaults{}, err
	}
	return d, nil
}

// checkAgentDefaults needs what reading or writing every agent type needs: a default changes them all.
func (a *Authz) checkAgentDefaults(ctx context.Context, action string) error {
	r, err := a.eval.Check(ctx, policy.CheckInput{
		Claims: claimsFromContext(ctx), Delegation: policy.DelegationFromContext(ctx),
		ResourceType: "agents", PathSegments: []string{"types"}, Action: action,
	})
	if err != nil {
		return fmt.Errorf("authz check agent defaults: %w", err)
	}
	if !r.Allow {
		return ErrForbidden
	}
	return nil
}

// GetAgentDefaults returns the tenant's defaults, the built-in ones when it saved none.
func (r *PostgresRepository) GetAgentDefaults(ctx context.Context, tenantID string) (AgentDefaults, error) {
	d := AgentDefaults{RepositoryContent: true}
	err := r.pool.QueryRow(ctx, `
		SELECT repository_content, updated_by, updated_by_name, updated_at FROM agent_defaults WHERE tenant_id = $1`, tenantID).
		Scan(&d.RepositoryContent, &d.UpdatedBy, &d.UpdatedByName, &d.UpdatedAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return AgentDefaults{}, fmt.Errorf("read agent defaults: %w", err)
	}
	return d, nil
}

// agentDefaultsEvent records a save of a tenant's defaults: who, and the value.
func agentDefaultsEvent(tenantID string, d AgentDefaults) events.Event {
	return events.Event{Type: events.AgentDefaultsUpdated, Tenant: tenantID, Subject: "agent-defaults",
		Entity: events.AgentDefaultsPayload{RepositoryContent: d.RepositoryContent, UpdatedBy: d.UpdatedBy, UpdatedByName: d.UpdatedByName}}
}

// PutAgentDefaults replaces the tenant's defaults and records the event with them.
func (r *PostgresRepository) PutAgentDefaults(ctx context.Context, tenantID string, d AgentDefaults) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		if _, err := r.pool.Exec(ctx, `
		INSERT INTO agent_defaults (tenant_id, repository_content, updated_by, updated_by_name, updated_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (tenant_id) DO UPDATE SET repository_content = $2, updated_by = $3, updated_by_name = $4, updated_at = $5`,
			tenantID, d.RepositoryContent, d.UpdatedBy, d.UpdatedByName, d.UpdatedAt); err != nil {
			return fmt.Errorf("write agent defaults: %w", err)
		}
		return events.Publish(ctx, r.pool, agentDefaultsEvent(tenantID, d))
	})
}

// SetAgentDefaults adds the routes of the tenant's agent defaults.
func (c *Controller) SetAgentDefaults(s *AgentDefaultsService) { c.defaults = s }

func (c *Controller) bootAgentDefaults(mux *api.Mux) {
	if c.defaults == nil {
		return
	}
	mux.Handle("GET /api/v1/agent-defaults", c.handleGetAgentDefaults)
	mux.Handle("PUT /api/v1/agent-defaults", c.handlePutAgentDefaults)
}

type putAgentDefaultsRequest struct {
	RepositoryContent *bool `json:"repository_content"`
}

func (c *Controller) handleGetAgentDefaults(w http.ResponseWriter, r *http.Request) {
	d, err := c.defaults.Get(r.Context())
	c.writeAgentDefaults(r.Context(), w, d, err)
}

func (c *Controller) handlePutAgentDefaults(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req putAgentDefaultsRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	if req.RepositoryContent == nil {
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeMissingField, "repository_content is required", nil), nil)
		return
	}
	d, err := c.defaults.Put(ctx, *req.RepositoryContent)
	c.writeAgentDefaults(ctx, w, d, err)
}

func (c *Controller) writeAgentDefaults(ctx context.Context, w http.ResponseWriter, d AgentDefaults, err error) {
	switch {
	case err == nil:
		api.JSON(ctx, w, c.logger, http.StatusOK, d)
	case declarative.WriteRefusal(ctx, w, c.logger, err):
	case errors.Is(err, ErrForbidden):
		api.ErrorResponse(ctx, w, c.logger, api.ForbiddenError(api.ErrCodeForbidden, "the agents:types scope is required", nil), nil)
	default:
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to serve the agent defaults", nil), err)
	}
}
