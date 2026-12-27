package triggers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	inferenceclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// triggerStore is what managing triggers touches: the triggers themselves, the
// one source read a webhook trigger needs to find its principal, the failure
// counter that re-enabling clears, and the declared triggers' reads and write.
type triggerStore interface {
	CreateTrigger(ctx context.Context, t *Trigger) error
	GetTrigger(ctx context.Context, tenantID, id string) (*Trigger, error)
	ListTriggers(ctx context.Context, tenantID, agentTypeID string) ([]Trigger, error)
	TriggerStats(ctx context.Context, tenantID string, triggerIDs []string, now time.Time, w StatsWindow) (map[string]TriggerStats, TenantTriggerStats, error)
	UpdateTrigger(ctx context.Context, t *Trigger, writeEnablement, writeRouting bool) error
	UpdateTriggerGrant(ctx context.Context, t *Trigger, writeEnablement bool, oldGrantID *string) error
	DeleteTrigger(ctx context.Context, tenantID, id string) error
	GetSource(ctx context.Context, tenantID, id string) (*WebhookSource, error)
	ResetConsecutiveFailures(ctx context.Context, triggerID string) error
	GetDeclaredTrigger(ctx context.Context, tenantID, name string) (*Trigger, error)
	TriggerNameTaken(ctx context.Context, tenantID, name, source string) (bool, error)
	ListDeclaredTriggers(ctx context.Context, tenantID string) ([]declarative.Declared, error)
	UpdateDeclaredTrigger(ctx context.Context, t *Trigger) error
	APITriggersNamed(ctx context.Context, tenantID, name string) ([]string, error)
	TakeOverTrigger(ctx context.Context, t *Trigger, uid string) error
	ReleaseTriggers(ctx context.Context, tenantID, uids string) error
	ListSources(ctx context.Context, tenantID string) ([]WebhookSource, error)
}

// agentTypeReader reads an agent type as a given bearer. Asked with the caller's bearer, it answers can_run for the caller.
type agentTypeReader interface {
	GetAgentType(ctx context.Context, caller agentsclient.Caller, id string) (agentsclient.AgentType, error)
}

// TriggerService owns a trigger's lifecycle: creating it with the identity and
// grants it runs under, editing it, and deleting it.
//
// Its collaborators are the ones creation actually needs. A trigger is
// provisioned with a principal and a grant (policy), reads the agent it binds,
// or each candidate of a routed trigger, from keelgate-agents as the caller
// (agents), checks that the caller holds a routed trigger's decision model scopes
// (eval), and enabling or disabling it moves work in the queue (admission).
type TriggerService struct {
	repo      triggerStore
	registry  *Registry
	policy    *policyclient.Client
	agents    *agentsclient.Client
	eval      scopeChecker
	admission *Admission
	tenants   authoringSwitch
	logger    logging.Logger
	// models tells which router a model is. Nil takes every model for a decision model.
	models modelCatalog
	// messages looks up and seals where message triggers send.
	messages messageTargets
	// selfToken is this binary's SYSTEM token, which reads the limits of factories.
	selfToken func(context.Context) (string, error)
}

// scopeChecker evaluates one scope against a caller's claims.
type scopeChecker interface {
	Check(ctx context.Context, input policy.CheckInput) (policy.Result, error)
}

// NewTriggerService constructs the trigger lifecycle half of Triggers.
func NewTriggerService(
	repo triggerStore,
	registry *Registry,
	policy *policyclient.Client,
	agents *agentsclient.Client,
	eval scopeChecker,
	admission *Admission,
	tenants authoringSwitch,
	logger logging.Logger,
) *TriggerService {
	return &TriggerService{repo: repo, registry: registry, policy: policy, agents: agents, eval: eval, admission: admission, tenants: tenants, logger: logger}
}

// WithSelfToken sets the token that the limit of a factory is read with.
func (s *TriggerService) WithSelfToken(selfToken func(context.Context) (string, error)) *TriggerService {
	s.selfToken = selfToken
	return s
}

// modelCatalog lists the models of a capability that a caller may use.
type modelCatalog interface {
	ModelsByCapability(ctx context.Context, bearer, capability string) ([]inferenceclient.DecisionModel, error)
}

// WithModelCatalog sets where the router kind of a routed trigger is read from.
func (s *TriggerService) WithModelCatalog(models modelCatalog) *TriggerService {
	s.models = models
	return s
}

// resolveRouter sets r.Router from the capability of its model, read as the
// caller. requested is what the request named, which is only checked. An
// unchanged model keeps the stored kind unless the request names another
// (routers ADR, section 2).
func (s *TriggerService) resolveRouter(ctx context.Context, requested string, r, stored *RoutingConfig) error {
	kind, err := s.routerKindOf(ctx, requested, r.Model, stored)
	if err != nil {
		return err
	}
	if requested != "" && requested != kind {
		return fmt.Errorf("%w: routing.router is %q, but %q is a %s router model", ErrValidation, requested, r.Model, kind)
	}
	r.Router = kind
	return nil
}

func (s *TriggerService) routerKindOf(ctx context.Context, requested, model string, stored *RoutingConfig) (string, error) {
	if stored != nil && stored.Model == model && (requested == "" || requested == stored.routerKind()) {
		return stored.routerKind(), nil
	}
	if s.models == nil {
		return RouterDecision, nil
	}
	bearer := callerOf(ctx).Bearer
	for _, c := range []struct{ capability, kind string }{
		{inferenceclient.CapabilityDecision, RouterDecision},
		{inferenceclient.CapabilityChat, RouterChat},
	} {
		listed, err := s.models.ModelsByCapability(ctx, bearer, c.capability)
		if errors.Is(err, inferenceclient.ErrModelsForbidden) {
			// A caller who may not list models can still name a decision model, as before.
			if requested == RouterChat {
				return "", &MissingScopesError{Scopes: []string{"inference:list"}}
			}
			return RouterDecision, nil
		}
		if err != nil {
			return "", fmt.Errorf("read the router model: %w", err)
		}
		if slices.ContainsFunc(listed, func(m inferenceclient.DecisionModel) bool { return m.ID == model }) {
			return c.kind, nil
		}
	}
	return "", fmt.Errorf("%w: routing.model %q is not a decision model or a chat model in this tenant's catalog", ErrValidation, model)
}

// ─── Triggers ─────────────────────────────────────────────────────────────────

// CreateTrigger binds a source event (webhook), a cron schedule (scheduled), an
// explicit fire call (manual) or a platform event (event) to an agent, or a
// source or platform event to a choice among candidate agents (a routed trigger).
// claims are the caller's, which a routed trigger's grant is checked against.
func (s *TriggerService) CreateTrigger(ctx context.Context, tenantID string, claims *token.PlatformClaims, req CreateTriggerRequest) (*Trigger, error) {
	if !s.tenants.APIAuthoringEnabled(tenantID) {
		return nil, declarative.ErrAPIAuthoringDisabled
	}
	if err := s.refuseDeclaredName(ctx, tenantID, req.Name); err != nil {
		return nil, err
	}
	if req.Kind == "" {
		req.Kind = KindWebhook // backward-compatible default
	}
	if err := validateTriggerCreate(req); err != nil {
		return nil, err
	}
	if req.TargetKind == TargetKindMessage {
		if err := s.authorizeMessage(ctx, tenantID, claims, &MessageTarget{Channel: req.Message.Channel, Integration: strings.TrimSpace(req.Message.Integration)}); err != nil {
			return nil, err
		}
	}
	t, principal, scopes, err := s.buildTrigger(ctx, tenantID, req, s.callerBinder(tenantID))
	if err != nil {
		return nil, err
	}
	if err = s.authorizeCheck(ctx, claims, nil, t); err != nil {
		return nil, err
	}
	// An event trigger's runs and deliveries carry the events it matches.
	if t.Kind == KindEvent {
		if err := s.authorizeCaller(ctx, claims, eventsReadScopes); err != nil {
			return nil, err
		}
	}
	// Each candidate passed can_run as it resolved; the caller must also hold the decision model's scopes (ADR Decision 17).
	if t.Routing != nil {
		if err := s.authorizeCaller(ctx, claims, routedCallerScopes(t.Routing)); err != nil {
			return nil, err
		}
		if err := s.resolveRouter(ctx, req.Routing.Router, t.Routing, nil); err != nil {
			return nil, err
		}
	}
	return s.provisionTrigger(ctx, t, principal, scopes)
}

// validateTriggerCreate runs the create validation of the request's kind.
func validateTriggerCreate(req CreateTriggerRequest) error {
	if req.AlertOver != "" && req.Kind != KindWebhook {
		return errAlertOverWebhookOnly
	}
	if req.FactoryID != "" && req.TargetKind != TargetKindMessage {
		return errFactoryOfAgents
	}
	switch req.Kind {
	case KindWebhook:
		return validateWebhookTriggerCreate(req)
	case KindScheduled:
		return validateScheduledTriggerCreate(req)
	case KindManual:
		return validateManualTriggerCreate(req)
	case KindEvent:
		return validateEventTriggerCreate(req)
	default:
		return fmt.Errorf("%w: unknown trigger kind %q", ErrValidation, req.Kind)
	}
}

// binder resolves an agent type a trigger binds. The API path reads it as the
// caller; the declared path takes it from the resource's refs.
type binder func(ctx context.Context, agentTypeID string) (*agentsclient.AgentType, error)

// callerBinder requires the caller to be able to run the agent, and refuses a
// delegated agent or one from another tenant.
func (s *TriggerService) callerBinder(tenantID string) binder {
	return func(ctx context.Context, agentTypeID string) (*agentsclient.AgentType, error) {
		at, err := requireRunAuthority(ctx, s.agents, agentTypeID)
		if err != nil {
			return nil, err
		}
		return at, refuseDelegatedBinding(at, tenantID, agentTypeID)
	}
}

// refuseDeclaredName refuses an API trigger name a declared trigger in the tenant holds.
func (s *TriggerService) refuseDeclaredName(ctx context.Context, tenantID, name string) error {
	taken, err := s.repo.TriggerNameTaken(ctx, tenantID, strings.TrimSpace(name), declarative.SourceDeclared)
	if err != nil {
		return err
	}
	if taken {
		return ErrDeclaredNameTaken
	}
	return nil
}

// refuseAPIWrite refuses an API change to a declared trigger or to any
// trigger in a locked tenant. Clearing an auto-pause stays available.
func (s *TriggerService) refuseAPIWrite(t *Trigger, req *UpdateTriggerRequest) error {
	if req != nil && t.AutoPausedAt != nil && reflect.DeepEqual(*req, UpdateTriggerRequest{Enabled: new(true)}) {
		return nil
	}
	if !s.tenants.APIAuthoringEnabled(t.TenantID) {
		return declarative.ErrAPIAuthoringDisabled
	}
	if t.Source == declarative.SourceDeclared && (!declarative.IsRepositoryUID(t.ResourceUID) || !onlyEnables(req)) {
		return declarative.ErrManagedByResource
	}
	return nil
}

// onlyEnables reports whether an edit turns a trigger on or off and does nothing else. The console may do that to a
// trigger that an import from a repository holds.
func onlyEnables(req *UpdateTriggerRequest) bool {
	return req != nil && req.Enabled != nil && reflect.DeepEqual(*req, UpdateTriggerRequest{Enabled: req.Enabled})
}

// refuseDelegatedBinding rejects an agent type that a trigger may not bind.
//
// Two refusals, one place, because they are the same question asked of the same
// lookup: is this agent type ours, and may an automated fire start it?
//
// Cross-tenant answers "not found in this tenant" rather than "forbidden": a
// caller who names an agent type belonging to someone else learns nothing about
// whether it exists.
//
// Delegated identity model: a delegated agent acts on behalf of the person who runs it, so a
// run with no person behind it is impossible — keelgate-agents refuses
// SERVICE-principal starts at run time, and binding is refused here first (the
// earlier, friendlier failure). identity_mode is immutable and the trigger's
// agent binding is immutable, so checking at create time makes "no trigger ever
// binds a delegated agent" an invariant; UpdateTrigger needs no counterpart.
func refuseDelegatedBinding(at *agentsclient.AgentType, tenantID, agentTypeID string) error {
	if at.TenantID != tenantID {
		return fmt.Errorf("%w: agent type %q not found in this tenant", ErrValidation, agentTypeID)
	}
	if at.IdentityMode == agentsclient.IdentityModeDelegated {
		return fmt.Errorf("%w: agent type %q uses the delegated identity model: delegated agents cannot be bound to automated triggers; only a person can start their runs", ErrValidation, agentTypeID)
	}
	return nil
}

// requireRunAuthority reads the agent type as the caller and requires keelgate-agents to report can_run.
// keelgate-agents answers with its run-start check, so the creator, a per-agent run scope and a covering scope all count.
// A trigger runs its agent under its own principal, so binding, steering and replaying it take that same authority.
// The read also gives create the canonical slug, resolved server-side rather than taken from the request.
func requireRunAuthority(ctx context.Context, agents agentTypeReader, agentTypeID string) (*agentsclient.AgentType, error) {
	at, err := agents.GetAgentType(ctx, callerOf(ctx), agentTypeID)
	switch {
	case errors.Is(err, agentsclient.ErrAgentTypeNotFound):
		return nil, fmt.Errorf("%w: agent type %q not found in this tenant", ErrValidation, agentTypeID)
	case errors.Is(err, agentsclient.ErrForbidden):
		return nil, fmt.Errorf("%w: agent type %q", ErrBindForbidden, agentTypeID)
	case err != nil:
		return nil, fmt.Errorf("check run access: %w", err)
	case !at.CanRun:
		return nil, fmt.Errorf("%w: agent type %q", ErrBindForbidden, agentTypeID)
	}
	return &at, nil
}

// requireRunAccess is requireRunAuthority for changes to an existing trigger, source or delivery.
// The caller named those, not the agent, so an agent they cannot see refuses the change as forbidden.
func requireRunAccess(ctx context.Context, agents agentTypeReader, agentTypeID string) error {
	_, err := requireRunAuthority(ctx, agents, agentTypeID)
	if errors.Is(err, ErrValidation) {
		return fmt.Errorf("%w: agent type %q", ErrBindForbidden, agentTypeID)
	}
	return err
}

// requireRunAccessForTrigger checks run access on every agent the trigger can start.
func requireRunAccessForTrigger(ctx context.Context, agents agentTypeReader, t Trigger) error {
	for _, agentTypeID := range runTargets(t) {
		if err := requireRunAccess(ctx, agents, agentTypeID); err != nil {
			return err
		}
	}
	return nil
}

// matchableLister lists the triggers a delivery on a source could start.
type matchableLister interface {
	ListMatchableTriggersForSource(ctx context.Context, sourceID string) ([]Trigger, error)
}

// requireRunAccessForSource checks run access on every agent a delivery on the source could start.
// A replay, a rotated secret and a source enabled or disabled each start or pause all of them.
func requireRunAccessForSource(ctx context.Context, repo matchableLister, agents agentTypeReader, sourceID string) error {
	matchable, err := repo.ListMatchableTriggersForSource(ctx, sourceID)
	if err != nil {
		return fmt.Errorf("list triggers on source: %w", err)
	}
	return requireRunAccessForTriggers(ctx, agents, matchable)
}

// requireRunAccessForTriggers checks run access on every agent the triggers can start, each once.
func requireRunAccessForTriggers(ctx context.Context, agents agentTypeReader, triggers []Trigger) error {
	checked := map[string]bool{}
	for _, t := range triggers {
		for _, agentTypeID := range runTargets(t) {
			if checked[agentTypeID] {
				continue
			}
			checked[agentTypeID] = true
			if err := requireRunAccess(ctx, agents, agentTypeID); err != nil {
				return err
			}
		}
	}
	return nil
}

// rollbackGrants deletes grants created for a trigger that then failed to
// persist, so a failed create leaves no authority behind.
func (s *TriggerService) rollbackGrants(ctx context.Context, triggerID string, grantIDs []string) {
	deleteGrantsBestEffort(ctx, s.policy, s.logger, "trigger create failed and grant cleanup failed",
		grantIDs, logging.Field{Key: "trigger_id", Value: triggerID})
}

// buildTrigger builds a validated create request into the trigger to store.
// A webhook trigger borrows its source's principal, returned as principal;
// scheduled and manual triggers get their own when provisioned. scopes are
// what the trigger's grant holds: the bound agent's run scopes, or every
// candidate's and the decision model's when it is routed.
func (s *TriggerService) buildTrigger(ctx context.Context, tenantID string, req CreateTriggerRequest, bind binder) (t *Trigger, principal string, scopes []string, err error) {
	t = &Trigger{
		TenantID:       tenantID,
		Kind:           req.Kind,
		TargetKind:     TargetKindAgent,
		Name:           strings.TrimSpace(req.Name),
		PromptTemplate: req.PromptTemplate,
		Enabled:        true,
	}
	switch req.Kind {
	case KindScheduled:
		t.ScheduleConfig = req.ScheduleConfig.withCommandOf(nil)
	case KindManual:
		t.ManualConfig = req.ManualConfig
	case KindEvent:
		if err = applyEventCreate(t, req); err != nil {
			return nil, "", nil, err
		}
	}
	if err = applyAdmissionCreate(t, req); err != nil {
		return nil, "", nil, err
	}
	if req.Kind == KindWebhook {
		if principal, err = s.applyWebhookCreate(ctx, t, req); err != nil {
			return nil, "", nil, err
		}
	}
	if req.TargetKind == TargetKindMessage {
		return t, principal, nil, s.buildMessage(ctx, t, req)
	}
	if req.TargetKind != TargetKindRouted {
		var at *agentsclient.AgentType
		if at, err = bind(ctx, req.AgentTypeID); err != nil {
			return nil, "", nil, err
		}
		t.AgentTypeID, t.AgentSlug = at.ID, at.Slug
		return t, principal, triggerRunScopes(at.Slug), s.checkLimits(ctx, t, at.FactoryLimit)
	}
	scopes, err = s.buildRouted(ctx, t, req, bind)
	return t, principal, scopes, err
}

// buildMessage makes t send the message of the request, within the limit of its factory.
func (s *TriggerService) buildMessage(ctx context.Context, t *Trigger, req CreateTriggerRequest) (err error) {
	t.TargetKind, t.FactoryID = TargetKindMessage, factoryColumn(req.FactoryID)
	if t.Message, err = s.messages.resolve(t.TenantID, *req.Message); err != nil {
		return err
	}
	limit, err := s.messageLimit(ctx, t.TenantID, t.FactoryID)
	if err != nil {
		return err
	}
	return s.checkLimits(ctx, t, limit)
}

// buildRouted makes t choose among the agents of the request, and returns the scopes of its grant.
func (s *TriggerService) buildRouted(ctx context.Context, t *Trigger, req CreateTriggerRequest, bind binder) (scopes []string, err error) {
	t.TargetKind = TargetKindRouted
	if t.Routing, err = resolveRouting(ctx, req.Routing, bind); err != nil {
		return nil, err
	}
	if err = t.Routing.oneFactory(nil); err != nil {
		return nil, err
	}
	t.Routing.Router = t.Routing.routerKind()
	if err = restrictRouting(t); err != nil {
		return nil, err
	}
	if scopes, err = routedGrantScopes(t.Routing); err != nil {
		return nil, err
	}
	return scopes, s.checkLimits(ctx, t, t.Routing.limits...)
}

// applyWebhookCreate copies a webhook trigger's source, matching and sender rules onto t, and returns the source's principal.
func (s *TriggerService) applyWebhookCreate(ctx context.Context, t *Trigger, req CreateTriggerRequest) (principal string, err error) {
	src, err := s.repo.GetSource(ctx, t.TenantID, req.SourceID)
	if err != nil {
		return "", err
	}
	if t.Coalesce, err = coalesceForCreate(req); err != nil {
		return "", err
	}
	if t.SenderRestriction, err = createSourceRules(s.registry, src.Provider, req, t.Coalesce); err != nil {
		return "", err
	}
	t.SourceID, t.EventType = src.ID, strings.TrimSpace(req.EventType)
	t.MatchCondition, t.MatchContains = req.MatchCondition, req.MatchContains
	t.AlertOver = req.AlertOver
	checked := *t
	checked.TargetKind = defaultTargetKind(req.TargetKind)
	return src.PrincipalID, validateAlertOver(s.registry, src.Provider, &checked)
}

// applyEventCreate copies an event trigger's matching and loop guard onto t.
func applyEventCreate(t *Trigger, req CreateTriggerRequest) (err error) {
	t.EventType, t.MatchCondition, t.MatchContains = strings.TrimSpace(req.EventType), req.MatchCondition, req.MatchContains
	t.IgnoreOwnRuns = new(req.IgnoreOwnRuns == nil || *req.IgnoreOwnRuns)
	t.Coalesce, err = coalesceForCreate(req)
	return err
}

// provisionTrigger gives a built trigger its id and grants and stores it. A
// scheduled or manual trigger gets its own SERVICE principal with the
// provisioning grant; a webhook trigger's grant goes to principal, its
// source's. Grants are removed if the create fails.
func (s *TriggerService) provisionTrigger(ctx context.Context, t *Trigger, principal string, scopes []string) (_ *Trigger, err error) {
	t.ID = uuid.NewString()
	if t.TargetKind == TargetKindMessage {
		// It calls no service of the platform, so it needs no principal and no right.
		return s.storeMessageTrigger(ctx, t)
	}
	var grants []string
	defer func() {
		if err != nil {
			s.rollbackGrants(ctx, t.ID, grants)
		}
	}()
	if t.Kind != KindWebhook {
		t.PrincipalID = "trigger:" + t.ID
		principal = t.PrincipalID
		var svcGrantID string
		if svcGrantID, err = s.policy.CreateGrant(ctx, t.TenantID, string(token.PrincipalTypeService), principal, sourceRunScopes, nil, false); err != nil {
			return nil, fmt.Errorf("create trigger service grant: %w", err)
		}
		grants = append(grants, svcGrantID)
		t.GrantIDSvc = &svcGrantID
	}
	grantID, err := s.policy.CreateGrant(ctx, t.TenantID, string(token.PrincipalTypeService), principal, scopes, nil, false)
	if err != nil {
		return nil, grantCreateError(err, t.Routing, t.AgentSlug)
	}
	grants = append(grants, grantID)
	t.GrantID = &grantID
	if err = s.repo.CreateTrigger(ctx, t); err != nil {
		return nil, err
	}
	s.logger.Info(ctx, "trigger created",
		logging.Field{Key: "trigger_id", Value: t.ID},
		logging.Field{Key: "kind", Value: t.Kind},
		logging.Field{Key: "target_kind", Value: t.TargetKind},
		logging.Field{Key: "source", Value: cmp.Or(t.Source, declarative.SourceAPI)},
		logging.Field{Key: "source_id", Value: t.SourceID},
		logging.Field{Key: "agent_slug", Value: t.AgentSlug},
	)
	return s.readBackTrigger(ctx, t), nil
}

// storeMessageTrigger stores a new message trigger. The answer holds the signing key of a web address, this once.
func (s *TriggerService) storeMessageTrigger(ctx context.Context, t *Trigger) (*Trigger, error) {
	key := takeSigningKey(t)
	if err := s.repo.CreateTrigger(ctx, t); err != nil {
		return nil, err
	}
	s.logger.Info(ctx, "message trigger created",
		logging.Field{Key: "trigger_id", Value: t.ID},
		logging.Field{Key: "kind", Value: t.Kind},
		logging.Field{Key: "channel", Value: t.Message.Channel},
	)
	return withSigningKey(s.readBackTrigger(ctx, t), key), nil
}

// takeSigningKey takes a new signing key off the trigger before it is stored: only its sealed form is kept.
func takeSigningKey(t *Trigger) string {
	if t.Message == nil || t.Message.SigningKey == "" {
		return ""
	}
	m := *t.Message
	key := m.SigningKey
	m.SigningKey = ""
	t.Message = &m
	return key
}

// withSigningKey puts a new signing key into the answer to the request that made it.
func withSigningKey(t *Trigger, key string) *Trigger {
	if t.Message != nil && key != "" {
		m := *t.Message
		m.SigningKey = key
		t.Message = &m
	}
	return t
}

// createSourceRules checks a new trigger against its source's provider: the
// chat schema, the routing join key included, then the sender restriction,
// which it returns normalized.
func createSourceRules(registry *Registry, provider string, req CreateTriggerRequest, coalesce *CoalesceConfig) (*SenderRestriction, error) {
	if err := validateChatTrigger(registry, provider, Trigger{
		EventType: strings.TrimSpace(req.EventType), PromptTemplate: req.PromptTemplate,
		MatchCondition: req.MatchCondition, MatchContains: req.MatchContains, Coalesce: coalesce,
		Routing: req.Routing,
	}); err != nil {
		return nil, err
	}
	return normalizeRestriction(registry, provider, req.SenderRestriction)
}

// readBackTrigger returns the trigger as it was actually stored, after a
// create or an update.
//
// The in-memory struct a write was built from is not the row: the repository
// fills in the per-kind admission defaults for everything the caller left unset,
// and created_at/updated_at are the database's. Returning the struct meant a
// create response carrying max_parallel 0 and a created_at of year one, which a
// console renders and a caller may echo straight back into a PATCH.
//
// Falls back to the in-memory trigger if the read fails: the write itself
// succeeded, so a failure here is a worse response, not a failure.
func (s *TriggerService) readBackTrigger(ctx context.Context, t *Trigger) *Trigger {
	stored, err := s.repo.GetTrigger(ctx, t.TenantID, t.ID)
	if err != nil {
		s.logger.Warn(ctx, "could not read back the stored trigger; returning the requested values",
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return t
	}
	return stored
}

// ListTriggers returns triggers for a tenant, optionally filtered by agent type
// and by kind. An unknown kind is rejected rather than silently matching
// nothing, so a caller misspelling ?kind= learns why instead of seeing an empty
// list and concluding they have no triggers.
func (s *TriggerService) ListTriggers(ctx context.Context, tenantID, agentTypeID, kind string) ([]Trigger, error) {
	triggers, err := s.repo.ListTriggers(ctx, tenantID, agentTypeID)
	if err != nil {
		return nil, err
	}
	if kind == "" {
		return triggers, nil
	}
	if kind != KindWebhook && kind != KindScheduled && kind != KindManual && kind != KindEvent {
		return nil, fmt.Errorf("%w: unknown trigger kind %q", ErrValidation, kind)
	}
	// Filtered here rather than in the query: kind is a low-cardinality
	// post-filter over a tenant's small trigger list, so it does not earn
	// another conditional in the SQL builder next to agent_type_id.
	filtered := make([]Trigger, 0, len(triggers))
	for _, t := range triggers {
		if t.Kind == kind {
			filtered = append(filtered, t)
		}
	}
	return filtered, nil
}

// ListTriggersWithStats is ListTriggers with each trigger's stats over w
// attached, and the tenant's stats beside them.
func (s *TriggerService) ListTriggersWithStats(ctx context.Context, tenantID, agentTypeID, kind string, w StatsWindow) ([]Trigger, TenantTriggerStats, error) {
	triggers, err := s.ListTriggers(ctx, tenantID, agentTypeID, kind)
	if err != nil {
		return nil, TenantTriggerStats{}, err
	}
	now := time.Now()
	ids := make([]string, len(triggers))
	for i := range triggers {
		ids[i] = triggers[i].ID
	}
	byTrigger, tenant, err := s.repo.TriggerStats(ctx, tenantID, ids, now, w)
	if err != nil {
		return nil, TenantTriggerStats{}, err
	}
	for i := range triggers {
		st, ok := byTrigger[triggers[i].ID]
		if !ok {
			st = emptyTriggerStats(now, w)
		}
		triggers[i].Stats = &st
	}
	return triggers, tenant, nil
}

// GetTrigger returns a single trigger.
func (s *TriggerService) GetTrigger(ctx context.Context, tenantID, id string) (*Trigger, error) {
	return s.repo.GetTrigger(ctx, tenantID, id)
}

// UpdateTrigger edits the mutable fields of a trigger. The agent binding, the
// kind and the target kind are immutable (recreate to retarget) — which is also
// why no delegated-agent check is needed for a single-agent trigger:
// CreateTrigger refuses delegated bindings, agent identity_mode is immutable,
// so no existing trigger can ever come to bind a delegated agent through an
// update. A routed trigger's candidates can change, so they are checked again.
// Edits to a single-agent trigger that change the prompt, manual inputs,
// schedule, event filters, sender restriction or enablement need run authority
// on the bound agent.
func (s *TriggerService) UpdateTrigger(ctx context.Context, tenantID, id string, claims *token.PlatformClaims, req UpdateTriggerRequest) (*Trigger, error) {
	return s.updateTriggerIf(ctx, tenantID, id, claims, req, nil)
}

// mayWriteTrigger refuses a write of the stored trigger that its caller may not make. nil refuses none.
type mayWriteTrigger func(ctx context.Context, stored *Trigger) error

func (f mayWriteTrigger) check(ctx context.Context, stored *Trigger) error {
	if f == nil {
		return nil
	}
	return f(ctx, stored)
}

// updateTriggerIf edits the trigger unless may refuses it, which it is asked for the row that each attempt read.
func (s *TriggerService) updateTriggerIf(ctx context.Context, tenantID, id string, claims *token.PlatformClaims, req UpdateTriggerRequest, may mayWriteTrigger) (*Trigger, error) {
	for attempt := 1; ; attempt++ {
		t, replacedGrant, err := s.updateTrigger(ctx, tenantID, id, claims, req, may)
		// A replaced grant has its own guard, which answers at the first conflict.
		if !errors.Is(err, ErrTriggerConflict) || replacedGrant || attempt == editAttempts {
			return t, err
		}
	}
}

// updateTrigger is one attempt at an edit. replaced reports that it made a new
// grant for the trigger's target.
func (s *TriggerService) updateTrigger(ctx context.Context, tenantID, id string, claims *token.PlatformClaims, req UpdateTriggerRequest, may mayWriteTrigger) (updated *Trigger, replaced bool, err error) {
	t, err := s.repo.GetTrigger(ctx, tenantID, id)
	if err != nil {
		return nil, false, err
	}
	if err = may.check(ctx, t); err != nil {
		return nil, false, err
	}
	wasEnabled := t.Enabled
	if err = s.refuseEdit(ctx, t, req); err != nil {
		return nil, false, err
	}
	if err = checkRetarget(t, req); err != nil {
		return nil, false, err
	}
	if err = s.authorizeEventChoice(ctx, t, claims, req); err != nil {
		return nil, false, err
	}
	changesRun := changesRunBehaviour(t, req)
	// A new target checks the current agents here and the new ones as it resolves them.
	if changesRun {
		if err = requireRunAccessForTrigger(ctx, s.agents, *t); err != nil {
			return nil, false, err
		}
	}

	if err = s.applyMessageUpdate(ctx, t, claims, req, changesRun); err != nil {
		return nil, false, err
	}

	// Everything that can be rejected happens first, and every side effect
	// happens after the row is stored. Draining a backlog is destructive and
	// irreversible, so running it before validation meant a request rejected on
	// its schedule or its admission bounds had already thrown away the queued
	// work of a trigger that is still enabled.
	applyTriggerEdits(t, req)
	if err = applyAdmissionUpdate(t, req); err != nil {
		return nil, false, err
	}
	if err = s.applyKindEdits(ctx, t, claims, req); err != nil {
		return nil, false, err
	}
	replaced, oldGrant, err := s.applyTargetUpdate(ctx, t, claims, req, changesRun)
	if err != nil {
		return nil, false, err
	}
	if req.Enabled != nil {
		applyEnabledFields(t, *req.Enabled)
	}
	key := takeSigningKey(t)
	if err = s.storeUpdate(ctx, t, req.Enabled != nil, req.namesTarget(), replaced, oldGrant); err != nil {
		return nil, replaced, err
	}
	if req.Enabled != nil {
		s.afterEnabledChange(ctx, *t, wasEnabled, *req.Enabled)
	}

	// Re-read so the response is the stored row, not the in-memory one the
	// write was built from — same reasoning as after create, and the same
	// helper, so the update path cannot drift from it.
	return withSigningKey(s.readBackTrigger(ctx, t), key), replaced, nil
}

// applyKindEdits applies what belongs to the trigger's kind, and the factory of one that starts no agent. The command of a schedule needs a right of its own.
func (s *TriggerService) applyKindEdits(ctx context.Context, t *Trigger, claims *token.PlatformClaims, req UpdateTriggerRequest) error {
	before := *t
	if err := applyKindConfigUpdate(t, req); err != nil {
		return err
	}
	if err := applyFactory(t, req.FactoryID); err != nil {
		return err
	}
	if err := s.applyKindUpdate(ctx, t, req); err != nil {
		return err
	}
	if err := s.checkMessageLimit(ctx, t, req); err != nil {
		return err
	}
	return s.authorizeCheckEdit(ctx, claims, &before, t, req)
}

// authorizeEventChoice requires events:read for any edit of an event trigger
// but its name, enablement and admission settings.
func (s *TriggerService) authorizeEventChoice(ctx context.Context, t *Trigger, claims *token.PlatformClaims, req UpdateTriggerRequest) error {
	if t.Kind != KindEvent {
		return nil
	}
	rest := req
	rest.Name, rest.Enabled, rest.AdmissionSettings = nil, nil, AdmissionSettings{}
	if reflect.DeepEqual(rest, UpdateTriggerRequest{}) {
		return nil
	}
	return s.authorizeCaller(ctx, claims, eventsReadScopes)
}

// changesRunBehaviour reports whether a PATCH changes what runs, what the agent is told or when it runs.
// Those edits need run authority on every agent the trigger can start; renames, coalescing and admission tuning do not.
// A new target changes the agent, or the candidates, the router model, the fallback or the join settings.
func changesRunBehaviour(t *Trigger, req UpdateTriggerRequest) bool {
	return req.PromptTemplate != nil || req.ManualConfig != nil || req.ScheduleConfig != nil ||
		req.SenderRestriction != nil || req.EventType != nil || req.MatchCondition != nil || req.MatchContains != nil ||
		req.IgnoreOwnRuns != nil || req.AlertOver != nil ||
		req.namesTarget() || (req.Enabled != nil && *req.Enabled != t.Enabled)
}

// runTargets are the agents a trigger can start: its bound agent, or every candidate of a routed trigger.
func runTargets(t Trigger) []string {
	if t.TargetKind == TargetKindMessage {
		return nil
	}
	if t.TargetKind == TargetKindRouted {
		if t.Routing == nil {
			return nil
		}
		return t.Routing.Candidates
	}
	return []string{t.AgentTypeID}
}

// refuseEdit refuses an edit the API may not make: one to a declared trigger
// or in a locked tenant, a rename to a declared trigger's name, and any edit
// but a disable to a sourceless trigger.
func (s *TriggerService) refuseEdit(ctx context.Context, t *Trigger, req UpdateTriggerRequest) error {
	if err := s.refuseAPIWrite(t, &req); err != nil {
		return err
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != t.Name {
		if err := s.refuseDeclaredName(ctx, t.TenantID, *req.Name); err != nil {
			return err
		}
	}
	return refuseSourceMissing(t, req)
}

// refuseSourceMissing rejects every edit to a trigger whose source was deleted
// except turning it off. Such a trigger cannot be re-linked.
func refuseSourceMissing(t *Trigger, req UpdateTriggerRequest) error {
	if !t.SourceMissing || reflect.DeepEqual(req, UpdateTriggerRequest{Enabled: new(false)}) {
		return nil
	}
	return fmt.Errorf("%w: the source of this trigger was deleted; the trigger can only be disabled or deleted", ErrValidation)
}

// checkRetarget checks that a request's target fields fit the target kind the
// trigger will have, and that a switch of kind names the new target.
func checkRetarget(t *Trigger, req UpdateTriggerRequest) error {
	stored := defaultTargetKind(t.TargetKind)
	kind := stored
	if req.TargetKind != nil {
		kind = *req.TargetKind
	}
	if err := validateTargetKind(kind, req.Routing); err != nil {
		return err
	}
	switch {
	case kind == TargetKindMessage || stored == TargetKindMessage:
		return checkMessageRetarget(stored, kind, req)
	case kind == TargetKindRouted && req.AgentTypeID != nil:
		return fmt.Errorf("%w: a routed trigger names its agents in routing.candidates, not agent_type_id", ErrValidation)
	case kind == TargetKindRouted && stored != kind && req.Routing == nil:
		return fmt.Errorf("%w: routing is required when target_kind is %q", ErrValidation, TargetKindRouted)
	case kind != TargetKindRouted && stored == TargetKindRouted && req.AgentTypeID == nil,
		req.AgentTypeID != nil && strings.TrimSpace(*req.AgentTypeID) == "":
		return fmt.Errorf("%w: agent_type_id is required when target_kind is %q", ErrValidation, TargetKindAgent)
	}
	return nil
}

// storeUpdate writes the edited trigger. When the trigger's grant was
// replaced, the write only lands while the stored grant is still the old one,
// so of two concurrent replacements one wins and the other undoes its new grant
// and returns ErrTriggerConflict. The old grant is then revoked, and a
// revocation that keeps failing is returned rather than reported as success.
func (s *TriggerService) storeUpdate(ctx context.Context, t *Trigger, writeEnablement, writeRouting, replaced bool, oldGrant *string) error {
	if !replaced {
		return s.repo.UpdateTrigger(ctx, t, writeEnablement, writeRouting)
	}
	if err := s.repo.UpdateTriggerGrant(ctx, t, writeEnablement, oldGrant); err != nil {
		s.rollbackGrants(ctx, t.ID, []string{*t.GrantID})
		return err
	}
	if oldGrant == nil {
		return nil
	}
	if err := revokeGrant(ctx, s.policy, *oldGrant); err != nil {
		s.logger.Error(ctx, "a trigger's replaced grant could not be revoked",
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "grant_id", Value: *oldGrant},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return &GrantRevokeError{TriggerID: t.ID, err: fmt.Errorf("%w: trigger %s is stored with grant %s, but its previous grant %s is still live: %w",
			ErrGrantRevokeFailed, t.ID, *t.GrantID, *oldGrant, err)}
	}
	return nil
}

// GrantRevokeError carries the trigger whose replaced grant is still live. The
// wrapped error names the grants and is for logs only.
type GrantRevokeError struct {
	TriggerID string
	err       error
}

func (e *GrantRevokeError) Error() string { return e.err.Error() }

func (e *GrantRevokeError) Unwrap() error { return e.err }

// Revoking a replaced grant is retried this many times, backing off from revokeBackoff.
const (
	revokeAttempts = 3
	revokeBackoff  = 100 * time.Millisecond
)

// revokeGrant deletes a grant, retrying a bounded number of times. A grant that
// is already gone is revoked.
func revokeGrant(ctx context.Context, policy *policyclient.Client, grantID string) error {
	backoff := revokeBackoff
	var err error
	for attempt := range revokeAttempts {
		if err = policy.DeleteGrant(ctx, grantID); err == nil || errors.Is(err, policyclient.ErrGrantNotFound) {
			return nil
		}
		if attempt == revokeAttempts-1 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff *= 2
	}
	return fmt.Errorf("revoke grant %s: %w", grantID, err)
}

// applyTriggerEdits copies the request's plain fields onto the trigger. Omitted
// fields leave the stored value alone: a PATCH that renames a trigger must not
// quietly reset anything else.
func applyTriggerEdits(t *Trigger, req UpdateTriggerRequest) {
	if req.Name != nil {
		t.Name = strings.TrimSpace(*req.Name)
	}
	if req.EventType != nil {
		t.EventType = strings.TrimSpace(*req.EventType)
	}
	if req.MatchCondition != nil {
		t.MatchCondition = req.MatchCondition
	}
	if req.PromptTemplate != nil {
		t.PromptTemplate = *req.PromptTemplate
	}
	if req.DedupeEnabled != nil {
		t.DedupeEnabled = *req.DedupeEnabled
	}
	if req.AutopauseEnabled != nil {
		t.AutopauseEnabled = *req.AutopauseEnabled
	}
	if req.AgentTypeID != nil {
		// The routing goes, so its join key is not checked against the other edits.
		t.Routing = nil
	}
}

// applyKindConfigUpdate applies the kind-specific configuration, validated
// exactly as at creation.
//
// Each config is applied only to the kind it belongs to: a schedule on a manual
// trigger is meaningless, and silently storing it would leave a trigger carrying
// configuration nothing reads. Validation happens before the value is applied,
// so a rejected update leaves the stored declaration untouched — and a
// declaration that could never be satisfied is caught here, while the caller can
// still fix it, rather than at fire time when they cannot.
func applyKindConfigUpdate(t *Trigger, req UpdateTriggerRequest) error {
	if req.ManualConfig != nil && t.Kind == KindManual {
		if err := validateManualInputs(req.ManualConfig); err != nil {
			return err
		}
		t.ManualConfig = req.ManualConfig
	}
	if req.ScheduleConfig != nil && t.Kind == KindScheduled {
		next := req.ScheduleConfig.withCommandOf(t.ScheduleConfig)
		if err := validateScheduleConfig(next); err != nil {
			return err
		}
		t.ScheduleConfig = next
	}
	return nil
}

// applyKindUpdate applies the matching settings of a webhook or event trigger
// and refuses them on the other kinds.
func (s *TriggerService) applyKindUpdate(ctx context.Context, t *Trigger, req UpdateTriggerRequest) error {
	if req.IgnoreOwnRuns != nil && t.Kind != KindEvent {
		return errIgnoreOwnRunsEventOnly
	}
	if err := applyAlertOver(t, req.AlertOver); err != nil {
		return err
	}
	switch t.Kind {
	case KindWebhook:
		if err := applyMatchingUpdate(t, req); err != nil {
			return err
		}
		return s.applySourceRules(ctx, t, req)
	case KindEvent:
		if req.SenderRestriction != nil {
			return errSenderRestrictionWebhookOnly
		}
		if err := applyMatchingUpdate(t, req); err != nil {
			return err
		}
		if editsMatching(req) || req.Coalesce != nil || req.Routing != nil {
			// The routing replacement lands after this check, so its join key is read from the request.
			checked := *t
			if req.Routing != nil {
				checked.Routing = req.Routing
			}
			if err := validateEventFields(checked); err != nil {
				return err
			}
		}
		if req.IgnoreOwnRuns != nil {
			t.IgnoreOwnRuns = new(*req.IgnoreOwnRuns)
		}
		return nil
	default:
		return refuseWebhookOnly(req.SenderRestriction, req.MatchContains, req.Coalesce)
	}
}

// errFactoryOfAgents refuses to name a factory for a trigger that starts agents, and errRoutingFactories a choice among agents
// of several factories.
var (
	errFactoryOfAgents  = fmt.Errorf("%w: a trigger that starts agents is in the factory of its agents; factory_id is for one that sends a message", ErrValidation)
	errRoutingFactories = fmt.Errorf("%w: the candidates are in different factories. A trigger chooses among the agents of one factory", ErrValidation)
)

// maxFactoryID bounds what a caller may name. An id that no factory has is General.
const maxFactoryID = 64

// factoryColumn is what a row stores for a factory: nothing for General.
func factoryColumn(id string) string {
	if id = strings.TrimSpace(id); id == "general" || len(id) > maxFactoryID {
		return ""
	}
	return id
}

// applyFactory moves a trigger that starts no agent to another factory.
func applyFactory(t *Trigger, id *string) error {
	if id == nil {
		return nil
	}
	if t.TargetKind != TargetKindMessage {
		return errFactoryOfAgents
	}
	t.FactoryID = factoryColumn(*id)
	return nil
}

// applyAlertOver replaces what the trigger does when an alert is over. The source's rules check it.
func applyAlertOver(t *Trigger, over *string) error {
	if over == nil {
		return nil
	}
	if t.Kind != KindWebhook {
		return errAlertOverWebhookOnly
	}
	t.AlertOver = *over
	return nil
}

// applyMatchingUpdate validates the event type and field keys when the request
// edits them, and replaces match_contains and coalesce when the request carries
// them. A PATCH that edits none of them is not checked.
func applyMatchingUpdate(t *Trigger, req UpdateTriggerRequest) error {
	if req.Coalesce != nil {
		coalesce, err := normalizeCoalesce(req.Coalesce)
		if err != nil {
			return err
		}
		t.Coalesce = coalesce
	}
	// Checked against the stored setting too, not only a new one: an overflow
	// change on a trigger that already coalesces must be refused as well.
	if err := validateCoalesceOverflow(t.Coalesce, t.Overflow); err != nil {
		return err
	}
	if err := validateMatchLists("match_condition", req.MatchCondition); err != nil {
		return err
	}
	if req.MatchContains != nil {
		if err := validateContains(req.MatchContains); err != nil {
			return err
		}
		t.MatchContains = req.MatchContains
	}
	if editsMatching(req) {
		if t.EventType == "" {
			return fmt.Errorf("%w: event_type is required for %s triggers", ErrValidation, t.Kind)
		}
		if err := validateFieldKeys(t.PromptTemplate, t.MatchCondition); err != nil {
			return err
		}
	}
	return nil
}

// editsMatching reports whether a PATCH edits a field that reads the payload:
// the event type, the prompt template or a match rule.
func editsMatching(req UpdateTriggerRequest) bool {
	return req.EventType != nil || req.PromptTemplate != nil || req.MatchCondition != nil || req.MatchContains != nil
}

// applySourceRules applies what depends on the source's provider: the chat
// schema on an edit, and the sender restriction. A PATCH that touches neither
// reads no source.
func (s *TriggerService) applySourceRules(ctx context.Context, t *Trigger, req UpdateTriggerRequest) error {
	edited := editsMatching(req) || req.Coalesce != nil
	follows := t.followsAlerts() && (edited || req.AlertOver != nil || req.Overflow != nil)
	if !edited && !follows && req.SenderRestriction == nil {
		return nil
	}
	src, err := s.repo.GetSource(ctx, t.TenantID, t.SourceID)
	if err != nil {
		return err
	}
	if edited {
		if err = validateChatTrigger(s.registry, src.Provider, *t); err != nil {
			return err
		}
	}
	if follows {
		if err = validateAlertOver(s.registry, src.Provider, t); err != nil {
			return err
		}
	}
	if req.SenderRestriction == nil {
		return nil
	}
	restriction, err := normalizeRestriction(s.registry, src.Provider, req.SenderRestriction)
	if err != nil {
		return err
	}
	t.SenderRestriction = restriction
	return nil
}

// normalizeRestriction validates a sender restriction against the source's
// adapter and returns it with ids normalized. An empty restriction is nil.
func normalizeRestriction(registry *Registry, provider string, r *SenderRestriction) (*SenderRestriction, error) {
	if r.empty() {
		return nil, nil
	}
	adapter, _ := registry.Get(provider)
	si, ok := adapter.(senderIdentifier)
	if !ok {
		return nil, fmt.Errorf("%w: %s sources do not identify senders, so a sender restriction cannot apply", ErrValidation, provider)
	}
	declared := si.Roles()
	out := &SenderRestriction{}
	for _, role := range r.Roles {
		if !slices.ContainsFunc(declared, func(d SenderRole) bool { return d.Value == role }) {
			return nil, fmt.Errorf("%w: role %q is not one of the roles %s reports: %s", ErrValidation, role, provider, roleValues(declared))
		}
		if !slices.Contains(out.Roles, role) {
			out.Roles = append(out.Roles, role)
		}
	}
	if len(r.IDs) > maxSenderIDs {
		return nil, fmt.Errorf("%w: a sender restriction lists at most %d ids", ErrValidation, maxSenderIDs)
	}
	for _, id := range r.IDs {
		id = si.NormalizeID(strings.TrimSpace(id))
		if id == "" {
			return nil, fmt.Errorf("%w: sender ids must not be empty", ErrValidation)
		}
		if len(id) > maxSenderIDLen {
			return nil, fmt.Errorf("%w: sender ids must be %d characters or fewer", ErrValidation, maxSenderIDLen)
		}
		if !slices.Contains(out.IDs, id) {
			out.IDs = append(out.IDs, id)
		}
	}
	return out, nil
}

// validateChatTrigger refuses, on a chat source, an event type outside the chat
// schema and a referenced field outside its fields and the meta fields. Other
// sources keep reading any payload path.
func validateChatTrigger(registry *Registry, provider string, t Trigger) error {
	adapter, ok := registry.Get(provider)
	if !ok || categoryOf(adapter) != CategoryChat {
		return nil
	}
	catalog := registry.Catalog(provider)
	if !slices.Contains(catalog.EventTypes(), t.EventType) {
		return fmt.Errorf("%w: event_type %q is not a chat event; chat sources take %s",
			ErrValidation, t.EventType, strings.Join(catalog.EventTypes(), ", "))
	}
	fields := catalog.Fields(t.EventType)
	for _, key := range referencedKeys(t) {
		// Only leaves: a parent such as user renders every key a platform puts under it.
		if isParentField(fields, key) || !slices.ContainsFunc(fields, func(f Field) bool { return f.Path == key }) {
			return fmt.Errorf("%w: %q is not a chat field; see the provider's fields for %s", ErrValidation, key, t.EventType)
		}
	}
	return nil
}

// roleValues lists declared role values for an error message.
func roleValues(roles []SenderRole) string {
	if len(roles) == 0 {
		return "none"
	}
	values := make([]string, len(roles))
	for i, r := range roles {
		values[i] = r.Value
	}
	return strings.Join(values, ", ")
}

// DeleteTrigger removes a trigger and all its policy grants.
func (s *TriggerService) DeleteTrigger(ctx context.Context, tenantID, id string) error {
	return s.deleteTriggerIf(ctx, tenantID, id, nil)
}

// deleteTriggerIf deletes the trigger unless may refuses it.
func (s *TriggerService) deleteTriggerIf(ctx context.Context, tenantID, id string, may mayWriteTrigger) error {
	t, err := s.repo.GetTrigger(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if err := may.check(ctx, t); err != nil {
		return err
	}
	if err := s.refuseAPIWrite(t, nil); err != nil {
		return err
	}
	return s.deleteTrigger(ctx, t)
}

// deleteTrigger drops the trigger's waiting fires, revokes its grants and deletes the row.
func (s *TriggerService) deleteTrigger(ctx context.Context, t *Trigger) error {
	tenantID, id := t.TenantID, t.ID
	// Anything still waiting has nowhere to go. Record it as cancelled (not a failure) rather
	// than letting it vanish: deleting a trigger with a backlog should be
	// visible in the delivery history, not silent.
	if s.admission != nil {
		_, _ = s.admission.Cancel(ctx, *t, "the trigger was deleted while this fire was waiting")
	}
	var grantIDs []string
	for _, gid := range []*string{t.GrantID, t.GrantIDSvc} {
		if gid != nil {
			grantIDs = append(grantIDs, *gid)
		}
	}
	deleteGrantsBestEffort(ctx, s.policy, s.logger, "failed to delete trigger grant",
		grantIDs, logging.Field{Key: "trigger_id", Value: id})
	return s.repo.DeleteTrigger(ctx, tenantID, id)
}

// afterEnabledChange runs the side effects of a toggle, AFTER the new state is
// stored.
//
// Order is the whole point. Draining first and persisting second leaves a window
// where the trigger is still enabled in the database with its backlog already
// gone: a fire admitted in that window is enqueued against a trigger that is
// about to be disabled, and nothing will ever claim it (claiming requires an
// enabled trigger) or reap it (the stale-claim reaper only touches claimed
// rows). Persisting first closes admission before the drain runs. The worker's
// orphan sweep is the backstop for anything that still lands in between.
func (s *TriggerService) afterEnabledChange(ctx context.Context, t Trigger, wasEnabled, enabled bool) {
	if enabled {
		if wasEnabled {
			return
		}
		// Leaving the counter at the threshold would pause the trigger again on
		// its very next failure, which is not what "turn it back on" means.
		if err := s.repo.ResetConsecutiveFailures(ctx, t.ID); err != nil {
			s.logger.Error(ctx, "failed to clear failure count on re-enable",
				logging.Field{Key: "trigger_id", Value: t.ID},
				logging.Field{Key: "error", Value: err.Error()},
			)
		}
		return
	}
	// Anything still waiting would drain into a trigger the admin just turned
	// off. Drop it visibly rather than silently.
	if wasEnabled && s.admission != nil {
		_, _ = s.admission.Drain(ctx, t, "the trigger was disabled while this fire was waiting")
	}
}
