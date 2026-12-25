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
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// The settings a tenant's agents take when they set none of their own.

// AgentDefaults are a tenant's defaults. A tenant that saved none uses what its repositories bring.
type AgentDefaults struct {
	RepositoryContent bool `json:"repository_content"`
	// StageLabelPrefix starts the label that names a ticket's stage. Empty shows no stage. StageLabelPrefixDeclared says that
	// the tenant's file sets it, which the API cannot change.
	StageLabelPrefix         string     `json:"stage_label_prefix"`
	StageLabelPrefixDeclared bool       `json:"stage_label_prefix_declared,omitempty"`
	UpdatedBy                string     `json:"updated_by,omitempty"`
	UpdatedByName            string     `json:"updated_by_name,omitempty"`
	UpdatedAt                *time.Time `json:"updated_at,omitempty"`
}

// AgentDefaultsChange is a save of some of the defaults. A nil field stays as it is.
type AgentDefaultsChange struct {
	RepositoryContent *bool
	StageLabelPrefix  *string
	UpdatedBy         string
	UpdatedByName     string
	UpdatedAt         time.Time
}

// ErrStagePrefixDeclared refuses a stage label prefix through the API while the tenant's file sets one.
var ErrStagePrefixDeclared = errors.New("the tenant's file sets the prefix of stage labels, so it can only be changed there")

// tenantDeclarations is what the tenant's file says that the defaults follow. declarative.Registry implements it.
type tenantDeclarations interface {
	authoringSwitch
	StageLabelPrefix(tenantID string) string
}

// agentDefaultsStore reads and writes a tenant's defaults. The Postgres repository implements it.
type agentDefaultsStore interface {
	GetAgentDefaults(ctx context.Context, tenantID string) (AgentDefaults, error)
	PutAgentDefaults(ctx context.Context, tenantID string, change AgentDefaultsChange) (AgentDefaults, error)
}

// AgentDefaultsService serves the tenant's defaults.
type AgentDefaultsService struct {
	store    agentDefaultsStore
	authz    *Authz
	declared tenantDeclarations
}

// NewAgentDefaultsService creates the service.
func NewAgentDefaultsService(store agentDefaultsStore, authz *Authz, declared tenantDeclarations) *AgentDefaultsService {
	return &AgentDefaultsService{store: store, authz: authz, declared: declared}
}

// Get returns the caller's tenant's defaults.
func (s *AgentDefaultsService) Get(ctx context.Context) (AgentDefaults, error) {
	if err := s.authz.checkAgentDefaults(ctx, "read"); err != nil {
		return AgentDefaults{}, err
	}
	tenantID := tenantFromContext(ctx)
	d, err := s.store.GetAgentDefaults(ctx, tenantID)
	return s.withDeclared(tenantID, d), err
}

// withDeclared puts what the tenant's file sets over the saved defaults.
func (s *AgentDefaultsService) withDeclared(tenantID string, d AgentDefaults) AgentDefaults {
	if prefix := s.declared.StageLabelPrefix(tenantID); prefix != "" {
		d.StageLabelPrefix, d.StageLabelPrefixDeclared = prefix, true
	}
	return d
}

// StageLabelPrefix returns the tenant's prefix of stage labels for the page of tickets, whose readers need no right to the
// defaults.
func (s *AgentDefaultsService) StageLabelPrefix(ctx context.Context, tenantID string) (string, bool, error) {
	d, err := s.store.GetAgentDefaults(ctx, tenantID)
	d = s.withDeclared(tenantID, d)
	return d.StageLabelPrefix, d.StageLabelPrefixDeclared, err
}

// Put saves the fields the change sets. A tenant locked to its files refuses.
func (s *AgentDefaultsService) Put(ctx context.Context, change AgentDefaultsChange) (AgentDefaults, error) {
	if err := s.authz.checkAgentDefaults(ctx, "write"); err != nil {
		return AgentDefaults{}, err
	}
	tenantID := tenantFromContext(ctx)
	if err := refuseAPIWrite(ctx, s.declared, tenantID, declarative.SourceAPI); err != nil {
		return AgentDefaults{}, err
	}
	if change.StageLabelPrefix != nil && s.declared.StageLabelPrefix(tenantID) != "" {
		return AgentDefaults{}, ErrStagePrefixDeclared
	}
	change.UpdatedAt = time.Now().UTC()
	if claims, ok := token.ClaimsFromContext(ctx); ok && claims != nil {
		change.UpdatedBy, change.UpdatedByName = claims.Subject, events.PrincipalNameOf(claims)
	}
	d, err := s.store.PutAgentDefaults(ctx, tenantID, change)
	return s.withDeclared(tenantID, d), err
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
		SELECT repository_content, stage_label_prefix, updated_by, updated_by_name, updated_at FROM agent_defaults WHERE tenant_id = $1`, tenantID).
		Scan(&d.RepositoryContent, &d.StageLabelPrefix, &d.UpdatedBy, &d.UpdatedByName, &d.UpdatedAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return AgentDefaults{}, fmt.Errorf("read agent defaults: %w", err)
	}
	return d, nil
}

// agentDefaultsEvent records a save of a tenant's defaults: who, and the value.
func agentDefaultsEvent(tenantID string, d AgentDefaults) events.Event {
	return events.Event{Type: events.AgentDefaultsUpdated, Tenant: tenantID, Subject: "agent-defaults",
		Entity: events.AgentDefaultsPayload{RepositoryContent: d.RepositoryContent, StageLabelPrefix: d.StageLabelPrefix, UpdatedBy: d.UpdatedBy, UpdatedByName: d.UpdatedByName}}
}

// PutAgentDefaults saves the fields the change sets, records the event with the result and returns it.
func (r *PostgresRepository) PutAgentDefaults(ctx context.Context, tenantID string, change AgentDefaultsChange) (AgentDefaults, error) {
	d := AgentDefaults{UpdatedBy: change.UpdatedBy, UpdatedByName: change.UpdatedByName, UpdatedAt: &change.UpdatedAt}
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		if err := r.pool.QueryRow(ctx, `
		INSERT INTO agent_defaults AS d (tenant_id, repository_content, stage_label_prefix, updated_by, updated_by_name, updated_at)
		VALUES ($1, COALESCE($2, TRUE), COALESCE($3, ''), $4, $5, $6)
		ON CONFLICT (tenant_id) DO UPDATE SET repository_content = COALESCE($2, d.repository_content),
			stage_label_prefix = COALESCE($3, d.stage_label_prefix), updated_by = $4, updated_by_name = $5, updated_at = $6
		RETURNING repository_content, stage_label_prefix`,
			tenantID, change.RepositoryContent, change.StageLabelPrefix, d.UpdatedBy, d.UpdatedByName, d.UpdatedAt).
			Scan(&d.RepositoryContent, &d.StageLabelPrefix); err != nil {
			return fmt.Errorf("write agent defaults: %w", err)
		}
		return events.Publish(ctx, r.pool, agentDefaultsEvent(tenantID, d))
	})
	if err != nil {
		return AgentDefaults{}, err
	}
	return d, nil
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
	// StageLabelPrefix is what the label starts with that names a ticket's stage. Empty shows no stage.
	StageLabelPrefix *string `json:"stage_label_prefix"`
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
	if req.RepositoryContent == nil && req.StageLabelPrefix == nil {
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeMissingField, "repository_content or stage_label_prefix is required", nil), nil)
		return
	}
	if req.StageLabelPrefix != nil && !v1alpha1.ValidStageLabelPrefix(*req.StageLabelPrefix) {
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeInvalidField, "stage_label_prefix "+v1alpha1.StageLabelPrefixRule,
			map[string]any{"field": "stage_label_prefix"}), nil)
		return
	}
	d, err := c.defaults.Put(ctx, AgentDefaultsChange{RepositoryContent: req.RepositoryContent, StageLabelPrefix: req.StageLabelPrefix})
	c.writeAgentDefaults(ctx, w, d, err)
}

func (c *Controller) writeAgentDefaults(ctx context.Context, w http.ResponseWriter, d AgentDefaults, err error) {
	switch {
	case err == nil:
		api.JSON(ctx, w, c.logger, http.StatusOK, d)
	case declarative.WriteRefusal(ctx, w, c.logger, err):
	case errors.Is(err, ErrStagePrefixDeclared):
		api.ErrorResponse(ctx, w, c.logger, api.ConflictError(api.ErrCodeConflict, err.Error(), nil), nil)
	case errors.Is(err, ErrForbidden):
		api.ErrorResponse(ctx, w, c.logger, api.ForbiddenError(api.ErrCodeForbidden, "the agents:types scope is required", nil), nil)
	default:
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to serve the agent defaults", nil), err)
	}
}
