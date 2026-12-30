package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

// Controller implements the keelgate-agents HTTP API.
type Controller struct {
	agentTypes   *AgentTypeService
	runs         *RunService
	environments *EnvironmentService
	drafts       *DraftService
	feed         *RunFeed
	verifier     *token.Verifier
	blocklist    mw.JTIBlocklist
	eval         policy.Evaluator
	routes       []routescopes.RouteScope
	basePath     string
	logger       logging.Logger
	// images, graders, services and suggestions add their routes when set.
	images            *ConsoleImages
	graders           *ConsoleGraders
	memories          *MemoryService
	evals             *EvalService
	services          *TeamServices
	suggestions       *SuggestionService
	repositoryImports *RepositoryImportService
	factories         *FactoryService
	// defaults adds the routes of the tenant's agent defaults when set.
	defaults *AgentDefaultsService
}

// NewController creates a keelgate-agents HTTP controller.
//
// routes is the same RouteScope slice that is registered with policy-service
// at startup (see cmd/keelgate-agents/main.go agentRoutes). It is also used at
// request time by ScopeEnforcementMiddleware to enforce route → required-scope
// bindings in-process. basePath must match the server's BasePath so the
// middleware can reconstruct full paths after http.StripPrefix.
// blocklist refuses a revoked delegation token before it expires. feed serves GET /api/v1/runs/stream.
func NewController(
	agentTypes *AgentTypeService,
	runs *RunService,
	environments *EnvironmentService,
	drafts *DraftService,
	feed *RunFeed,
	verifier *token.Verifier,
	blocklist mw.JTIBlocklist,
	eval policy.Evaluator,
	routes []routescopes.RouteScope,
	basePath string,
	logger logging.Logger,
) *Controller {
	if blocklist == nil {
		panic("agents.NewController requires the list of revoked tokens")
	}
	return &Controller{
		agentTypes:   agentTypes,
		runs:         runs,
		environments: environments,
		drafts:       drafts,
		feed:         feed,
		verifier:     verifier,
		blocklist:    blocklist,
		eval:         eval,
		routes:       routes,
		basePath:     basePath,
		logger:       logger,
	}
}

func (c *Controller) GroupedBy() string { return "" }

// Middleware applies authentication to every route except the unauthenticated
// /health probe.
//
//   - Public /api/v1 routes get the full chain: JWT auth, delegation parsing,
//     and route→scope enforcement.
//   - Internal callback routes get JWT auth ONLY. The enforcement
//     proxy adds the agent's platform token to every platform call from an
//     instance. ScopeEnforcementMiddleware is intentionally
//     omitted: the route→scope table (agentRoutes) only covers the public
//     surface, and agent principals hold no route scopes — running it would
//     deny every callback with "no route match". Per-run authorization (binding
//     the calling agent's tenant + slug to the target run) is enforced in each
//     internal handler via runs.AuthorizeAgentCallback.
func (c *Controller) Middleware() mw.MiddlewareHandler {
	publicChain := mw.MiddlewareChain(
		mw.AuthMiddlewareWithRevocation(c.verifier, c.blocklist, c.logger),
		mw.DelegationMiddlewareWithBlocklist(c.logger, c.verifier, c.blocklist),
		mw.ScopeEnforcementMiddleware(c.eval, c.routes, c.basePath, c.logger),
	)
	internalChain := mw.MiddlewareChain(
		mw.AuthMiddleware(c.verifier, c.logger),
	)
	return func(next http.Handler) http.Handler {
		public := publicChain(next)
		internal := internalChain(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/health":
				next.ServeHTTP(w, r)
			case strings.HasPrefix(r.URL.Path, "/internal/"):
				internal.ServeHTTP(w, r)
			default:
				public.ServeHTTP(w, r)
			}
		})
	}
}

func (c *Controller) Boot(mux *api.Mux) {
	// Public API
	mux.Handle("GET /health", c.handleHealth)
	// Draft routes live on a SIBLING prefix, not under /agent-types: ServeMux
	// rejects "GET /api/v1/agent-types/drafts/{id}" as ambiguous against the
	// existing "GET /api/v1/agent-types/{id}/effective-access" (neither is more
	// specific — both match ".../drafts/effective-access"), and panics at boot.
	c.bootAgentDefaults(mux)
	mux.Handle("POST /api/v1/agent-type-drafts", c.handleCreateDraft)
	mux.Handle("GET /api/v1/agent-type-drafts", c.handleListDrafts)
	mux.Handle("GET /api/v1/agent-type-drafts/{id}", c.handleGetDraft)
	mux.Handle("PATCH /api/v1/agent-type-drafts/{id}", c.handleUpdateDraft)
	mux.Handle("DELETE /api/v1/agent-type-drafts/{id}", c.handleDeleteDraft)
	mux.Handle("POST /api/v1/agent-types", c.handleCreateAgentType)
	mux.Handle("POST /api/v1/agent-types/effective-access", c.handleEffectiveAccessPreview)
	mux.Handle("GET /api/v1/agent-types", c.handleListAgentTypes)
	mux.Handle("GET /api/v1/agent-types/{id}", c.handleGetAgentType)
	mux.Handle("GET /api/v1/agent-types/{id}/effective-access", c.handleGetEffectiveAccess)
	mux.Handle("GET /api/v1/agent-types/{id}/mentionables", c.handleMentionables)
	mux.Handle("GET /api/v1/agent-types/{id}/graders", c.handleAgentGraders)
	mux.Handle("GET /api/v1/agent-types/{id}/graders/{name}", c.handleAgentGrader)
	mux.Handle("PATCH /api/v1/agent-types/{id}", c.handleUpdateAgentType)
	mux.Handle("DELETE /api/v1/agent-types/{id}", c.handleDeleteAgentType)
	mux.Handle("POST /api/v1/environments", c.handleCreateEnvironment)
	mux.Handle("GET /api/v1/environments", c.handleListEnvironments)
	mux.Handle("GET /api/v1/environments/{id}", c.handleGetEnvironment)
	mux.Handle("PUT /api/v1/environments/{id}", c.handleUpdateEnvironment)
	mux.Handle("DELETE /api/v1/environments/{id}", c.handleDeleteEnvironment)
	mux.Handle("GET /api/v1/environments/{id}/setup", c.handleEnvironmentSetup)
	mux.Handle("DELETE /api/v1/environments/{id}/setup", c.handleClearEnvironmentSetup)
	mux.Handle("GET /api/v1/sandbox-images", c.handleListSandboxImages)
	c.bootImageWrites(mux)
	c.bootTeamServices(mux)
	if c.suggestions != nil {
		mux.Handle("POST /api/v1/environment-suggestions", c.handleSuggestEnvironment)
		mux.Handle("GET /api/v1/environment-suggestions/repositories", c.handleSuggestionRepositories)
	}
	c.bootGraderWrites(mux)
	c.bootAgentConfigs(mux)
	c.bootMemories(mux)
	c.bootEvals(mux)
	c.bootFactories(mux)
	c.bootRepositoryImports(mux)
	c.bootFactoryExports(mux)
	mux.Handle("GET /api/v1/environment-sizes", c.handleEnvironmentSizes)
	mux.Handle("GET /api/v1/runtime-capacity", c.handleCapacity)
	mux.Handle("GET /api/v1/environment-software", c.handleEnvironmentSoftware)
	mux.Handle("POST /api/v1/runs", c.handleStartRun)
	mux.Handle("GET /api/v1/runs", c.handleListRuns)
	mux.Handle("GET /api/v1/runs/stats", c.handleTenantRunStats)
	mux.Handle("GET /api/v1/runs/activity", c.handleRunActivity)
	mux.Handle("GET /api/v1/runs/failures", c.handleRunFailures)
	mux.Handle("GET /api/v1/runs/stream", c.handleStreamRuns)
	mux.Handle("GET /api/v1/runs/skill-usage", c.handleSkillUsage)
	mux.Handle("GET /api/v1/runs/queue", c.handleRunQueue)
	mux.Handle("GET /api/v1/runs/tickets", c.handleTickets)
	mux.Handle("GET /api/v1/runs/tickets/{id}/time", c.handleTicketTime)
	mux.Handle("GET /api/v1/run-outcomes", c.handleRunOutcomes)
	mux.Handle("GET /api/v1/run-stats/{slug}", c.handleRunStats)
	mux.Handle("GET /api/v1/runs/{id}", c.handleGetRun)
	mux.Handle("DELETE /api/v1/runs/{id}", c.handleTerminateRun)
	mux.Handle("POST /api/v1/runs/{id}/messages", c.handleSendMessage)
	mux.Handle("POST /api/v1/runs/{id}/interrupt", c.handleInterruptRun)
	mux.Handle("POST /api/v1/runs/{id}/end", c.handleEndRun)
	mux.Handle("POST /api/v1/runs/{id}/front", c.handleMoveRunToFront)
	mux.Handle("POST /api/v1/runs/{id}/run-again", c.handleRunAgain)
	mux.Handle("GET /api/v1/runs/{id}/events", c.handleRunEvents)
	mux.Handle("GET /api/v1/runs/{id}/grades", c.handleRunGrades)
	mux.Handle("GET /api/v1/runs/{id}/link-chain", c.handleLinkChain)

	// Internal — session-manager callbacks (authorizeCallback restricts these to the run's agent)
	mux.Handle("POST /internal/runs/{id}/state", c.handleRunStateCallback)
	mux.Handle("POST /internal/runs/{id}/events", c.handlePushEvent)
	mux.Handle("POST /internal/runs/{id}/summary", c.handleSetRunSummary)
	mux.Handle("POST /internal/runs/{id}/provision-sandbox", c.handleProvisionSandbox)
	mux.Handle("GET /internal/runs/{id}/sandbox", c.handleGetRunSandbox)
	mux.Handle("GET /internal/runs/{id}/trace-parent", c.handleGetRunTraceParent)
	mux.Handle("GET /internal/runs/{id}/chain", c.handleGetRunChain)
	mux.Handle("POST /internal/runs/{id}/objects", c.handleRecordRunObjects)
	mux.Handle("GET /internal/runs/{id}/environments", c.handleListRunEnvironments)
}

// handleHealth returns liveness status.
func (c *Controller) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"status": "ok"})
}

// withCallerBearerFrom lifts r's bearer into ctx for calls made on the caller's behalf.
// AuthMiddleware has already verified the token; this carries the raw string.
func withCallerBearerFrom(ctx context.Context, r *http.Request) context.Context {
	return WithCallerBearer(ctx, strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
}

// ── Agent Types ───────────────────────────────────────────────────────────────

func (c *Controller) handleCreateAgentType(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req CreateAgentTypeRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	// Tenant is derived from the verified platform claims by the service layer;
	// any request-body tenant_id is ignored.
	// The model is required: a session runs only the agent type's own model.
	if strings.TrimSpace(req.Name) == "" || req.Slug == "" || req.ModelID == nil || *req.ModelID == "" {
		apiErr := api.ValidationError(api.ErrCodeMissingField, "name, slug, and model_id are required", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	at, err := c.agentTypes.CreateAgentType(withCallerBearerFrom(ctx, r), req)
	if err != nil {
		if declarative.WriteRefusal(ctx, w, c.logger, err) {
			return
		}
		if errors.Is(err, ErrSlugTaken) {
			apiErr := api.ConflictError(api.ErrCodeResourceExists, "slug already taken for this tenant", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrAttachmentDeleted) {
			api.ErrorResponse(ctx, w, c.logger, api.ConflictError(api.ErrCodeConflict, attachmentDeletedMessage(err), nil), nil)
			return
		}
		if invalidAgentTypeField(err) {
			apiErr := api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrBundlesUnavailable) {
			apiErr := api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, "Skill bundles are unavailable right now. Try again later.", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, err)
			return
		}
		if errors.Is(err, ErrGrantNotWritten) {
			apiErr := api.ServiceUnavailableError(errCodeGrantNotWritten, "The agent's access could not be checked, so nothing was created. Try again later.", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, err)
			return
		}
		if errors.Is(err, ErrIdentityModeWriteForbidden) || errors.Is(err, ErrScopeCeiling) {
			// 403 with the explicit reason: the message names the missing
			// scopes and, for a mode refusal, the identity model's stakes.
			apiErr := api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to create agent type", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusCreated, at)
}

// includeEffectiveAccess is the include value that adds each listed agent type's effective connectors.
const includeEffectiveAccess = "effective_access"

// splitIDs splits a comma-separated id list, dropping blanks.
func splitIDs(raw string) []string {
	var ids []string
	for id := range strings.SplitSeq(raw, ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func (c *Controller) handleListAgentTypes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// Tenant is derived from the verified platform claims; query-string is ignored.
	// The bearer lets can_edit resolve the caller's scopes for the ceiling check.
	query := r.URL.Query()
	withAccess := false
	switch include := query.Get("include"); include {
	case "":
	case includeEffectiveAccess:
		withAccess = true
	default:
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "include must be effective_access", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	var (
		types []AgentType
		err   error
	)
	switch {
	case query.Has("ids") && query.Has("bundle"):
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "ids and bundle cannot be combined", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	case query.Has("ids"):
		types, err = c.agentTypes.ListAgentTypesByIDs(withCallerBearerFrom(ctx, r), splitIDs(query.Get("ids")), withAccess)
	case withAccess:
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "include=effective_access needs ids", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	case query.Has("bundle"):
		types, err = c.agentTypes.ListAgentTypesByBundle(withCallerBearerFrom(ctx, r), query.Get("bundle"))
	default:
		types, err = c.agentTypes.ListAgentTypes(withCallerBearerFrom(ctx, r))
	}
	if err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to list agent types", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"agent_types": types})
}

func (c *Controller) handleGetAgentType(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")

	at, err := c.agentTypes.GetAgentType(withCallerBearerFrom(ctx, r), id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "agent type not found", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to get agent type", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusOK, at)
}

// handleGetEffectiveAccess returns the resolved access view (egress posture +
// environment + connector auto-egress, combined) for an agent type.
// AgentTypeService.GetEffectiveAccess runs the agent-type read check.
func (c *Controller) handleGetEffectiveAccess(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	access, err := c.agentTypes.GetEffectiveAccess(ctx, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "agent type not found", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to resolve effective access", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, access)
}

// handleEffectiveAccessPreview resolves the access view for a draft (unsaved)
// connectivity config — backs the live preview as the user edits.
// Authenticated-only via the /api/v1/agent-types POST binding (the binding's
// real scope check is the mode-qualified create in the service layer, which a
// preview never reaches); nothing is persisted, and the preview reveals only
// what the caller can already resolve for their own tenant.
func (c *Controller) handleEffectiveAccessPreview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req EffectiveAccessPreviewRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	access, err := c.agentTypes.PreviewEffectiveAccess(ctx, req)
	if err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to preview effective access", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, access)
}

// errCodeGrantNotWritten answers an edit that was not saved because the policy service did not take its grant.
const errCodeGrantNotWritten = "grant_not_written"

// writeGrantEditError answers the two ways the grant refuses an edit, and reports whether it did.
func (c *Controller) writeGrantEditError(ctx context.Context, w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, ErrGrantNotWritten):
		apiErr := api.ServiceUnavailableError(errCodeGrantNotWritten, "The agent's access could not be updated, so nothing was saved. Try again later.", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
	case errors.Is(err, ErrConflict):
		apiErr := api.ConflictError(api.ErrCodeConflict, "the agent is being deleted or changed at the same time", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
	default:
		return false
	}
	return true
}

func (c *Controller) handleUpdateAgentType(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")

	var req UpdateAgentTypeRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	req.ID = id
	if req.Name != nil && strings.TrimSpace(*req.Name) == "" {
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "name cannot be empty", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	if req.ModelID != nil && *req.ModelID == "" {
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "model_id cannot be cleared", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	at, err := c.agentTypes.UpdateAgentType(withCallerBearerFrom(ctx, r), req)
	if err != nil {
		c.agentUpdateRefused(ctx, w, err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusOK, at)
}

// agentUpdateRefused answers a failed change of an agent.
func (c *Controller) agentUpdateRefused(ctx context.Context, w http.ResponseWriter, err error) {
	if declarative.WriteRefusal(ctx, w, c.logger, err) {
		return
	}
	if errors.Is(err, ErrNotFound) {
		apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "agent type not found", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	if c.heldBack(ctx, w, err) {
		return
	}
	if errors.Is(err, ErrAttachmentDeleted) {
		api.ErrorResponse(ctx, w, c.logger, api.ConflictError(api.ErrCodeConflict, attachmentDeletedMessage(err), nil), nil)
		return
	}
	if invalidAgentTypeField(err) || errors.Is(err, ErrIdentityModeImmutable) {
		apiErr := api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	if errors.Is(err, ErrBundlesUnavailable) {
		apiErr := api.ServiceUnavailableError(api.ErrCodeServiceUnavailable, "Skill bundles are unavailable right now. Try again later.", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	if c.writeGrantEditError(ctx, w, err) {
		return
	}
	if errors.Is(err, ErrIdentityModeWriteForbidden) || errors.Is(err, ErrScopeCeiling) {
		apiErr := api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	apiErr := api.InternalError(api.ErrCodeInternalError, "failed to update agent type", nil)
	api.ErrorResponse(ctx, w, c.logger, apiErr, err)
}

func (c *Controller) handleDeleteAgentType(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")

	if err := c.agentTypes.DeleteAgentType(ctx, id); err != nil {
		if declarative.WriteRefusal(ctx, w, c.logger, err) {
			return
		}
		if errors.Is(err, errDeletionRuns) {
			apiErr := api.ConflictError(api.ErrCodeConflict, "the agent is being deleted", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrConflict) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "agent type not found or not in active state", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrIdentityModeWriteForbidden) || errors.Is(err, ErrScopeCeiling) {
			apiErr := api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to delete agent type", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}

// ── Runs ──────────────────────────────────────────────────────────────────────

func (c *Controller) handleStartRun(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req StartRunRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxMessageBody)
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	// Tenant and created_by are derived from the verified platform claims;
	// request-body values for tenant_id are ignored.
	if req.AgentTypeID == "" {
		apiErr := api.ValidationError(api.ErrCodeMissingField, "agent_type_id is required", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	// A delegated agent's run start forwards the caller's bearer to POST
	// /identity/delegation (delegated-agent-identity ADR, Decision 3).
	ctx = withCallerBearerFrom(ctx, r)

	run, err := c.runs.StartRun(ctx, req)
	if err != nil {
		if !c.writeMentionError(ctx, w, err) {
			apiErr, logged := startRunError(err)
			api.ErrorResponse(ctx, w, c.logger, apiErr, logged)
		}
		return
	}

	status := http.StatusCreated
	if run.AlreadyStarted {
		status = http.StatusOK
	}
	api.JSON(ctx, w, c.logger, status, run)
}

// startRunError is the response to a failed start, and the error to log with it, which is nil when the caller can
// put the request right.
func startRunError(err error) (apiErr *api.APIError, logged error) {
	if apiErr = startRunRequestError(err); apiErr != nil {
		return apiErr, nil
	}
	switch {
	case errors.Is(err, ErrDelegationUnavailable):
		return api.InternalError(api.ErrCodeInternalError,
			"this agent uses the delegated identity model and no delegation could be minted; the run was not started", nil), err
	case errors.Is(err, ErrRunModelFixed), errors.Is(err, ErrRunModelInvalid), errors.Is(err, ErrInvalidReasoningEffort), errors.Is(err, ErrInvalidFramework):
		return api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil), nil
	// The message names the scope a person lacks.
	case errors.Is(err, ErrRunChoiceRefused), errors.Is(err, ErrRunModelNotHeld):
		return api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil), nil
	case errors.Is(err, ErrRunModelGrant):
		return api.InternalError(api.ErrCodeInternalError,
			"the agent's access to the chosen model could not be written; the run was not started", nil), err
	case errors.Is(err, ErrForbidden):
		// A refused start is the caller's answer, not a server fault. It
		// also has to arrive as 403 for the caller to tell it apart from a
		// broken service: keelgate-triggers retries a refusal while a young
		// grant propagates, and cannot do so if the refusal reads as 500.
		msg := "not permitted to start runs for this agent"
		var denied *runStartDeniedError
		if errors.As(err, &denied) {
			msg = denied.Message()
		}
		return api.ForbiddenError(api.ErrCodeForbidden, msg, nil), err
	}
	return api.InternalError(api.ErrCodeInternalError, "failed to start run", nil), err
}

// startRunRequestError is the response to a start refused for its agent, its caller or what it records of its
// origin, nil for any other error.
func startRunRequestError(err error) *api.APIError {
	if limit, ok := errors.AsType[*TicketLimitError](err); ok {
		return api.ConflictError(api.ErrCodeConflict, limit.Error(), map[string]any{"reason": "ticket_limit"})
	}
	if atFactoryLimit(err) {
		return api.ConflictError(api.ErrCodeConflict, err.Error(), map[string]any{"reason": "factory_limit"})
	}
	switch {
	case errors.Is(err, ErrNotFound):
		return api.NotFoundError(api.ErrCodeResourceNotFound, "agent type not found", nil)
	case errors.Is(err, ErrDelegatedRunPrincipal):
		return api.ForbiddenError(api.ErrCodeForbidden,
			"this agent uses the delegated identity model: runs can only be started by a person (HUMAN or PAT principal)", nil)
	case errors.Is(err, ErrTriggerAttributionRefused):
		return api.ForbiddenError(api.ErrCodeForbidden,
			"only a service principal may record a run as started by a trigger", nil)
	case errors.Is(err, ErrTriggerAttributionIncomplete):
		return api.ValidationError(api.ErrCodeMissingField,
			"trigger_id is required when attributing a run to a trigger", nil)
	case errors.Is(err, ErrRunLoop):
		return api.ConflictError(api.ErrCodeConflict, ErrRunLoop.Error(), map[string]any{"reason": "run_loop"})
	case errors.Is(err, ErrRerunRefused), errors.Is(err, ErrRunAgainOpen):
		return api.ConflictError(api.ErrCodeConflict, err.Error(), map[string]any{"reason": "rerun_refused"})
	case errors.Is(err, ErrRunAgainRefused):
		return api.ForbiddenError(api.ErrCodeForbidden, "only a trigger may name a run in rerun_of", nil)
	case errors.Is(err, ErrRunSourcesRefused), errors.Is(err, ErrRunEventRefused):
		return api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil)
	case errors.Is(err, ErrInvalidChain), errors.Is(err, ErrInvalidCheck), errors.Is(err, ErrRunSourcesInvalid), errors.Is(err, ErrRunEventInvalid), errors.Is(err, ErrTriggerKindInvalid), errors.Is(err, ErrTriggerIdleTimeoutInvalid),
		errors.Is(err, ErrRunSenderInvalid):
		return api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil)
	}
	return nil
}

// handleListRuns handles GET /api/v1/runs?agent_type_id=&state=&started_by=&created_by=&mine=&started_by_user=&trigger_kind=&q=&created_after=&created_before=&ended_after=&ended_before=&error=&limit=&cursor=, clamping limit to maxRunsLimit.
// agent_type_id, state and trigger_kind may repeat; started_by=trigger keeps runs a trigger started, mine=true keeps runs the caller created or whose sender was matched to the caller, and started_by_user keeps runs whose sender was matched to that user id, or to the caller for me.
func (c *Controller) handleListRuns(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	// Tenant is derived from the verified platform claims; query-string is ignored.
	p, agentTypeIDs, apiErr := parseRunFilters(q)
	if apiErr != nil {
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	p.Limit = defaultRunsLimit
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			apiErr := api.ValidationError(api.ErrCodeInvalidField, "limit must be a positive integer", map[string]any{"field": "limit"})
			api.ErrorResponse(ctx, w, c.logger, apiErr, err)
			return
		}
		p.Limit = min(n, maxRunsLimit)
	}
	var err error
	if p.After, err = decodeRunCursor(q.Get("cursor")); err != nil {
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "cursor is not a valid pagination cursor", map[string]any{"field": "cursor"})
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	page, err := c.runs.ListRuns(ctx, agentTypeIDs, p)
	if err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to list runs", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	runs := page.Runs
	if runs == nil {
		runs = []Run{}
	}
	var next *string
	if page.NextCursor != "" {
		next = &page.NextCursor
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"runs": runs, "next_cursor": next, "limit": p.Limit})
}

// handleRunQueue handles GET /api/v1/runs/queue?run_id=: the queued runs the caller may read, in line, and what each waits
// for. run_id may repeat and narrows the answer, which holds at most maxRunsLimit runs. total is how many there are.
func (c *Controller) handleRunQueue(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	runs, err := c.runs.QueuedRuns(ctx, r.URL.Query()["run_id"])
	if err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to read the queue of runs", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"runs": runs[:min(len(runs), maxRunsLimit)], "total": len(runs)})
}

// parsePeriod reads the period and time_zone queries, writing the 400 and
// reporting false when one is invalid. It returns the time now in that zone,
// whose calendar days the period's window holds.
func (c *Controller) parsePeriod(w http.ResponseWriter, r *http.Request) (usagewindow.Period, time.Time, bool) {
	period, err := usagewindow.Parse(r.URL.Query().Get("period"))
	var loc *time.Location
	if err == nil {
		loc, err = usagewindow.ParseZone(r.URL.Query().Get("time_zone"))
	}
	if err != nil {
		apiErr := api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil)
		api.ErrorResponse(r.Context(), w, c.logger, apiErr, err)
		return "", time.Time{}, false
	}
	return period, time.Now().In(loc), true
}

// handleRunOutcomes handles GET /api/v1/run-outcomes?period=24h|7d|30d|90d&time_zone=.
func (c *Controller) handleRunOutcomes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	period, now, ok := c.parsePeriod(w, r)
	if !ok {
		return
	}
	window := usagewindow.For(period, now)
	out, err := c.runs.RunOutcomes(ctx, window.Start, window.End)
	if err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to count run outcomes", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}

// handleRunStats handles GET /api/v1/run-stats/{slug}?period=24h|7d|30d|90d&time_zone=.
func (c *Controller) handleRunStats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	period, now, ok := c.parsePeriod(w, r)
	if !ok {
		return
	}
	out, err := c.runs.AgentRunStats(ctx, r.PathValue("slug"), period, now)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "agent type not found", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to get run stats", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}

// handleTenantRunStats handles GET /api/v1/runs/stats?period=24h|7d|30d|90d&time_zone=: the
// run stats of every agent type whose runs the caller may read.
func (c *Controller) handleTenantRunStats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	period, now, ok := c.parsePeriod(w, r)
	if !ok {
		return
	}
	out, err := c.runs.TenantRunStats(ctx, period, now)
	if err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to get run stats", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}

func (c *Controller) handleGetRun(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")

	run, err := c.runs.GetRunWithUsage(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to get run", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusOK, run)
}

func (c *Controller) handleTerminateRun(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")

	if err := c.runs.TerminateRun(ctx, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to terminate run", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}

func (c *Controller) handleEndRun(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if err := c.runs.EndRun(ctx, r.PathValue("id")); err != nil {
		if errors.Is(err, ErrNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to end run", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.NoBody(w, http.StatusNoContent)
}

// invalidMessageRecord reports whether a message was refused for a malformed chain, source, event or sender.
func invalidMessageRecord(err error) bool {
	return errors.Is(err, ErrInvalidChain) || errors.Is(err, ErrRunSourcesInvalid) ||
		errors.Is(err, ErrRunEventInvalid) || errors.Is(err, ErrRunSenderInvalid)
}

func (c *Controller) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")

	var req SendMessageRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxMessageBody)
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	if req.Content == "" {
		apiErr := api.ValidationError(api.ErrCodeMissingField, "content is required", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	// Mentions of repositories are checked with the caller's own token.
	if err := c.runs.SendMessage(withCallerBearerFrom(ctx, r), id, req); err != nil {
		if c.writeMentionError(ctx, w, err) {
			return
		}
		if errors.Is(err, ErrNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrTriggerAttributionRefused) {
			apiErr := api.ForbiddenError(api.ErrCodeForbidden,
				"only a service principal may send a message as a trigger", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrTriggerAttributionIncomplete) {
			apiErr := api.ValidationError(api.ErrCodeMissingField,
				"trigger_id is required when attributing a message to a trigger", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrRunSourcesRefused) || errors.Is(err, ErrRunEventRefused) {
			apiErr := api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if atFactoryLimit(err) {
			api.ErrorResponse(ctx, w, c.logger, api.ConflictError(api.ErrCodeConflict, err.Error(), map[string]any{"reason": "factory_limit"}), nil)
			return
		}
		if invalidMessageRecord(err) {
			apiErr := api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrDelegatedRunSteer) {
			// 403 with the explicit reason, not 404: visibility already admitted
			// the caller (a tenant admin), so existence is not being protected.
			apiErr := api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		// The reason detail tells a caller that can wait for a starting run
		// apart from one that should give up on a closed run.
		if errors.Is(err, ErrRunStarting) {
			apiErr := api.ConflictError(api.ErrCodeConflict, "run is starting", map[string]any{"reason": "run_starting"})
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrRunNotAcceptingMessages) {
			apiErr := api.ConflictError(api.ErrCodeConflict, "run is not accepting messages", map[string]any{"reason": "run_closed"})
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to send message", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.NoBody(w, http.StatusAccepted)
}

func (c *Controller) handleInterruptRun(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")

	if err := c.runs.InterruptRun(ctx, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrDelegatedRunSteer) {
			apiErr := api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrRunNotAcceptingMessages) {
			apiErr := api.ConflictError(api.ErrCodeResourceExists, "run is not active", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to interrupt run", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.NoBody(w, http.StatusAccepted)
}

// ── Internal callbacks ────────────────────────────────────────────────────────

type runStateCallbackRequest struct {
	From RunState `json:"from"`
	To   RunState `json:"to"`
}

// authorizeCallback binds the agent principal carried by the (already
// JWT-authenticated) internal request to the target run before the handler
// proceeds. It writes the appropriate error response and returns false on deny.
// See RunService.AuthorizeAgentCallback.
func (c *Controller) authorizeCallback(ctx context.Context, w http.ResponseWriter, id string) bool {
	switch err := c.runs.AuthorizeAgentCallback(ctx, id); {
	case err == nil:
		return true
	case errors.Is(err, ErrNotFound):
		apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
	case errors.Is(err, ErrForbidden):
		apiErr := api.ForbiddenError(api.ErrCodeForbidden, "caller is not authorized for this run", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
	default:
		apiErr := api.InternalError(api.ErrCodeInternalError, "callback authorization failed", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
	}
	return false
}

func (c *Controller) handleRunStateCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if !c.authorizeCallback(ctx, w, id) {
		return
	}

	var req runStateCallbackRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}

	if err := c.runs.TransitionRunState(ctx, id, req.From, req.To); err != nil {
		if errors.Is(err, ErrRunTransitionRefused) {
			apiErr := api.ValidationError(api.ErrCodeInvalidField, err.Error(), nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if errors.Is(err, ErrConflict) {
			apiErr := api.ConflictError(api.ErrCodeResourceExists, "state transition conflict", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to transition run state", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}

// handleStreamEvents serves a Server-Sent Events stream for a run.
//
// On connect: subscribes to the in-memory PubSub first (to avoid a gap),
// run-event read bounds: a long run accumulates hundreds of events, so the JSON
// read is always paginated and capped.
const (
	defaultRunEventLimit = 50
	maxRunEventLimit     = 200
)

// runEventDTO is the JSON shape of a recorded run event (RunEvent has no json tags
// because the SSE path formats events by hand).
type runEventDTO struct {
	SequenceNo int64           `json:"sequence_no"`
	EventType  string          `json:"event_type"`
	Payload    json.RawMessage `json:"payload"`
	CreatedAt  time.Time       `json:"created_at"`
}

// handleRunEvents serves a run's events as Server-Sent Events (the default, for the
// live UI stream) or, when the caller asks for application/json, as a single
// paginated JSON page. The JSON form backs non-streaming readers such as the keelgate
// MCP runs.events tool; the SSE behavior is unchanged.
func (c *Controller) handleRunEvents(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		c.handleListEvents(w, r)
		return
	}
	c.handleStreamEvents(w, r)
}

// handleListEvents returns one capped, cursor-paginated page of a run's recorded
// events as JSON: events after `after_seq` (default 0), at most `limit` (default 50,
// max 200). The response carries `next_seq` (advance the cursor) and `has_more` so a
// caller can tail a long conversation without ever pulling the whole transcript.
func (c *Controller) handleListEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")

	// Existence + tenant scoping (GetRun returns ErrNotFound on tenant mismatch).
	run, err := c.runs.GetRun(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil), nil)
			return
		}
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to get run", nil), err)
		return
	}

	afterSeq := queryInt(r, "after_seq", 0)
	limit := queryInt(r, "limit", defaultRunEventLimit)
	if limit <= 0 {
		limit = defaultRunEventLimit
	}
	if limit > maxRunEventLimit {
		limit = maxRunEventLimit
	}

	events, run, err := c.runs.recordedEvents(ctx, run, int64(afterSeq))
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to list run events", nil), err)
		return
	}
	hasMore := len(events) > limit
	if hasMore {
		events = events[:limit]
	}
	out := make([]runEventDTO, len(events))
	nextSeq := int64(afterSeq)
	for i, ev := range events {
		out[i] = runEventDTO{SequenceNo: ev.SequenceNo, EventType: ev.EventType, Payload: ev.Payload, CreatedAt: ev.CreatedAt}
		nextSeq = ev.SequenceNo
	}
	page := map[string]any{
		"events":   out,
		"next_seq": nextSeq,
		"has_more": hasMore,
	}
	if run.RecordDeletedAt != nil {
		page["record_deleted_at"], page["record_kept_days"] = run.RecordDeletedAt, run.RecordKeptDays
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, page)
}

// queryInt reads an integer query parameter, falling back to def when absent or
// malformed.
func queryInt(r *http.Request, key string, def int) int {
	if v := r.URL.Query().Get(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// replays persisted events from run_events (honoring Last-Event-ID), then
// streams live pushed events until the client disconnects.
func (c *Controller) handleStreamEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")

	run, err := c.runs.GetRun(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to get run", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		apiErr := api.InternalError(api.ErrCodeInternalError, "streaming not supported", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	var afterSeqNo int64
	if lastID := r.Header.Get("Last-Event-ID"); lastID != "" {
		if n, parseErr := strconv.ParseInt(lastID, 10, 64); parseErr == nil {
			afterSeqNo = n
		}
	}

	// Register subscriber BEFORE replaying from DB — events pushed during replay
	// are buffered in the channel and will be emitted after the replay loop.
	ch, cancel := c.runs.SubscribeRun(id)
	defer cancel()

	// Replay persisted events from DB, read before the headers so a failure still has a status.
	events, run, err := c.runs.recordedEvents(ctx, run, afterSeqNo)
	if err != nil {
		c.logger.Error(ctx, "Failed to list run events for SSE replay",
			logging.Field{Key: "run_id", Value: id},
			logging.Field{Key: "error", Value: err.Error()},
		)
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to list run events", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	// The stream ends with the reader's token and at the run list stream's lifetime cap.
	ctx, stop := streamDeadline(ctx)
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	// A first body byte makes browsers report the stream open before its first event,
	// and retry has them reconnect after one second.
	_, _ = io.WriteString(w, "retry: 1000\n: open\n\n")
	flusher.Flush()

	if run.RecordDeletedAt != nil {
		writeSSE(w, 0, eventRecordDeleted, *run.RecordDeletedAt, json.RawMessage(fmt.Sprintf(`{"kept_days":%d}`, run.RecordKeptDays)))
	}
	var lastReplayedSeqNo int64
	for _, ev := range events {
		writeSSE(w, ev.SequenceNo, ev.EventType, ev.CreatedAt, ev.Payload)
		if ev.SequenceNo > lastReplayedSeqNo {
			lastReplayedSeqNo = ev.SequenceNo
		}
	}
	flusher.Flush()

	c.streamLive(ctx, w, flusher, ch, lastReplayedSeqNo)
}

// streamLive writes the run's pushed events until the client goes, the hub closes ch, or the token is revoked.
// Durable events (SequenceNo > 0) that arrived in the channel while the DB replay was in progress are skipped if
// their sequence number was already sent, preventing double delivery.
func (c *Controller) streamLive(ctx context.Context, w io.Writer, flusher http.Flusher, ch <-chan PushedEvent, lastReplayedSeqNo int64) {
	ticker := time.NewTicker(runStreamHeartbeat)
	defer ticker.Stop()
	for {
		select {
		case ev, open := <-ch:
			// The hub closes a stream that cannot take a recorded event. The browser resumes after the last one it got.
			if !open {
				return
			}
			if ev.SequenceNo > 0 && ev.SequenceNo <= lastReplayedSeqNo {
				continue
			}
			writeSSE(w, ev.SequenceNo, ev.Type, ev.At, ev.Payload)
			flusher.Flush()
		case <-ticker.C:
			if mw.RevokedSince(ctx, c.blocklist) {
				return
			}
			_, _ = io.WriteString(w, ": keepalive\n\n")
			flusher.Flush()
		case <-ctx.Done():
			return
		}
	}
}

// writeSSE writes one event. data is an envelope: "at" is when keelgate-agents
// recorded the event (or received it, for streaming-only types) and "payload"
// is the event as stored, so clients never stamp events with their own clock.
func writeSSE(w io.Writer, seqNo int64, eventType string, at time.Time, payload json.RawMessage) {
	if len(bytes.TrimSpace(payload)) == 0 {
		payload = json.RawMessage("{}")
	}
	if seqNo > 0 {
		fmt.Fprintf(w, "id: %d\n", seqNo)
	}
	fmt.Fprintf(w, "event: %s\ndata: {\"at\":%q,\"payload\":%s}\n\n", eventType, at.UTC().Format(time.RFC3339Nano), payload)
}

// eventTypeName is the shape of an event type. The stream writes the type into its event line as it is, so a line
// break would start a field of the sender's choosing. The list of types stays open: a session-manager may add one.
var eventTypeName = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

// handlePushEvent receives an event pushed by a session-manager instance, records the
// durable ones, and fans out to any live SSE subscribers for that run.
func (c *Controller) handlePushEvent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if !c.authorizeCallback(ctx, w, id) {
		return
	}

	var ev PushedEvent
	if !api.DecodeJSON(ctx, r, w, c.logger, &ev) {
		return
	}
	if !eventTypeName.MatchString(ev.Type) {
		apiErr := api.ValidationError(api.ErrCodeInvalidField, "type must be 1 to 64 characters of a to z, 0 to 9 and _", map[string]any{"field": "type"})
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	if err := c.runs.PublishEvent(ctx, id, ev); err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to record run event", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}

// setRunSummaryRequest is the body for POST /internal/runs/{id}/summary.
type setRunSummaryRequest struct {
	Summary string `json:"summary"`
}

// handleSetRunSummary receives the LLM-generated task summary from a
// session-manager instance, which generates it from the run's initial message over
// the agent's own authorized inference path. The write is set-once and
// best-effort.
func (c *Controller) handleSetRunSummary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if !c.authorizeCallback(ctx, w, id) {
		return
	}

	var req setRunSummaryRequest
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}

	if err := c.runs.SetRunSummary(ctx, id, req.Summary); err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to set run summary", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	api.JSON(ctx, w, c.logger, http.StatusNoContent, nil)
}

// handleGetRunSandbox reports the run's sandbox without creating one, for a
// session-manager whose own memory has none. 404 means the run has no sandbox,
// which is the answer that legitimately routes pre-sandbox work locally.
func (c *Controller) handleGetRunSandbox(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if !c.authorizeCallback(ctx, w, id) {
		return
	}

	sandbox, err := c.runs.GetSandbox(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoSandbox) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "no sandbox for this run", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to look up the sandbox", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	// exec_token goes only to the session-manager that owns the run, which
	// authorizeCallback has already bound to this run.
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{
		"endpoint":   sandbox.Endpoint,
		"exec_token": sandbox.ExecToken,
	})
}

// traceParentCaller is the SYSTEM principal allowed to read a run's trace context.
const traceParentCaller = "egress-gateway"

// handleGetRunTraceParent returns the run's stored traceparent, empty when the run has none.
// Any SYSTEM token is not enough: the caller must be the egress gateway.
func (c *Controller) handleGetRunTraceParent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !mw.IsSystemCaller(ctx, traceParentCaller) {
		apiErr := api.ForbiddenError(api.ErrCodeForbidden, "caller is not authorized to read run trace context", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}

	traceParent, err := c.runs.TraceParent(ctx, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to look up the run trace context", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]string{"trace_parent": traceParent})
}

// runObjectsCaller is the SYSTEM principal allowed to report what a run created.
const runObjectsCaller = "egress-gateway"

// handleRecordRunObjects records the objects the egress gateway saw a run create.
func (c *Controller) handleRecordRunObjects(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !mw.IsSystemCaller(ctx, runObjectsCaller) {
		apiErr := api.ForbiddenError(api.ErrCodeForbidden, "caller is not authorized to record run objects", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	var req struct {
		Tenant  string      `json:"tenant"`
		Objects []RunSource `json:"objects"`
	}
	if !api.DecodeJSON(ctx, r, w, c.logger, &req) {
		return
	}
	err := c.runs.RecordRunObjects(ctx, r.PathValue("id"), req.Tenant, req.Objects)
	switch {
	case errors.Is(err, ErrNotFound):
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil), nil)
	case errors.Is(err, ErrRunObjectsInvalid):
		api.ErrorResponse(ctx, w, c.logger, api.BadRequestError(api.ErrCodeInvalidField, err.Error(), nil), nil)
	case err != nil:
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to record run objects", nil), err)
	default:
		api.JSON(ctx, w, c.logger, http.StatusAccepted, map[string]string{"status": "recorded"})
	}
}

// runChainCaller is the SYSTEM principal allowed to read a run's chain: the
// trigger consumer, for an event an agent caused from the run.
const runChainCaller = "keelgate-triggers"

// handleGetRunChain returns the chain of the run when it belongs to the agent
// and tenant in the query, and an empty chain otherwise.
func (c *Controller) handleGetRunChain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !mw.IsSystemCaller(ctx, runChainCaller) {
		apiErr := api.ForbiddenError(api.ErrCodeForbidden, "caller is not authorized to read a run chain", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
		return
	}
	q := r.URL.Query()
	chain, err := c.runs.RunChain(ctx, r.PathValue("id"), q.Get("tenant"), q.Get("agent"))
	if err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to read the run chain", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	triggers := chain.triggers
	if triggers == nil {
		triggers = []string{}
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{
		"caused_by": chain.causedBy, "chain_depth": chain.depth, "trigger_ids": triggers,
	})
}

func (c *Controller) handleProvisionSandbox(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if !c.authorizeCallback(ctx, w, id) {
		return
	}

	// The body names the environment. An older session-manager sends none.
	var req sandboxEnvironmentRequest
	if err := api.DecodeCleanBody(r, &req); err != nil && !errors.Is(err, io.EOF) {
		api.ErrorResponse(ctx, w, c.logger, api.ClassifyDecodeError(err), err)
		return
	}
	sandbox, err := c.runs.ProvisionSandboxWithin(ctx, id, req.Environment, req.Replace, time.Duration(max(0, req.PatienceSeconds))*time.Second)
	if err != nil {
		if errors.Is(err, errSandboxPreparing) {
			// Not a failure: the session-manager asks again and waits for the same sandbox.
			api.ErrorResponse(ctx, w, c.logger, api.ServiceUnavailableError(sessionmanager.ErrCodeSandboxPreparing, err.Error(), nil), nil)
			return
		}
		if c.writeEnvironmentChoiceError(ctx, w, err) {
			return
		}
		if errors.Is(err, ErrNotFound) {
			apiErr := api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil)
			api.ErrorResponse(ctx, w, c.logger, apiErr, nil)
			return
		}
		if ue, ok := errors.AsType[*unschedulableError](err); ok {
			// The host has no room for the container yet. The session-manager retries and passes the reason on.
			api.ErrorResponse(ctx, w, c.logger, api.ServiceUnavailableError(sessionmanager.ErrCodeSandboxUnschedulable, ue.reason, nil), nil)
			return
		}
		if ne, ok := errors.AsType[*notReadyError](err); ok {
			// The container started but never became ready. The session-manager retries and passes its state on.
			api.ErrorResponse(ctx, w, c.logger, api.ServiceUnavailableError(sessionmanager.ErrCodeSandboxNotReady, ne.detail, nil), nil)
			return
		}
		if errors.Is(err, errSandboxImagePending) {
			// The current image has not been validated yet. The session-manager retries.
			api.ErrorResponse(ctx, w, c.logger, api.ServiceUnavailableError(sessionmanager.ErrCodeSandboxImagePending, err.Error(), nil), nil)
			return
		}
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to provision sandbox", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}

	// exec_token goes only to the session-manager that owns the run:
	// authorizeCallback has already bound the caller to this run.
	api.JSON(ctx, w, c.logger, http.StatusOK, sandbox)
}

// writeEnvironmentChoiceError answers a refused environment choice, or a sandbox
// too small for its work, with a 409 whose message the agent reads. It reports
// whether err was one.
func (c *Controller) writeEnvironmentChoiceError(ctx context.Context, w http.ResponseWriter, err error) bool {
	for _, target := range []error{ErrEnvironmentNotAttached, ErrEnvironmentSwitch, ErrEnvironmentRequired, ErrSandboxImageUnavailable, ErrSandboxOutOfMemory, ErrEnvironmentUnfit} {
		if errors.Is(err, target) {
			api.ErrorResponse(ctx, w, c.logger, api.ConflictError(api.ErrCodeConflict, err.Error(), nil), nil)
			return true
		}
	}
	return false
}

// handleListRunEnvironments lists the environments the run's agent may use.
func (c *Controller) handleListRunEnvironments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if !c.authorizeCallback(ctx, w, id) {
		return
	}
	envs, err := c.runs.ListRunEnvironments(ctx, id)
	if err != nil {
		apiErr := api.InternalError(api.ErrCodeInternalError, "failed to list environments", nil)
		api.ErrorResponse(ctx, w, c.logger, apiErr, err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, map[string]any{"environments": envs})
}

// sandboxEnvironmentRequest names the environment of a sandbox. Replace
// switches a live sandbox to it.
type sandboxEnvironmentRequest struct {
	Environment string `json:"environment"`
	Replace     bool   `json:"replace"`
	// PatienceSeconds is how long the session-manager waits for an answer. After it, a sandbox whose software or setup
	// script still takes time is answered as such. Zero, as an older session-manager sends, waits for the end.
	PatienceSeconds int `json:"patience_seconds"`
}

// attachmentDeletedMessage is the part of a save's failure that names what was deleted.
func attachmentDeletedMessage(err error) string {
	var gone *attachmentDeleted
	if errors.As(err, &gone) {
		return gone.Error()
	}
	return ErrAttachmentDeleted.Error()
}

// invalidAgentTypeField reports an agent-type write the request itself got wrong. The handler answers it with a 400.
func invalidAgentTypeField(err error) bool {
	for _, target := range []error{ErrInvalidConnectivity, ErrInvalidConnector, ErrInvalidIdentityMode, ErrInvalidFramework, ErrInvalidGuardrails, ErrInvalidEnvironment, ErrInvalidSlug, ErrInvalidMaxConcurrentRuns, ErrInvalidIdleTimeout, ErrInvalidReasoningEffort, ErrInvalidRunModelChoice, ErrUnknownBundle, ErrTooManyBundles, ErrUnknownScope, ErrUnknownFactory, policy.ErrFactoryLimit} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}
