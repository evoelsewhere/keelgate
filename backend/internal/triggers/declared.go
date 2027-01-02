package triggers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/google/uuid"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// SourceService and TriggerService are the declarative.Appliers for
// TriggerSource and Trigger resources. They run the API's validation and
// provisioning with no caller.

var nameConflict = declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: "an item created through the API already has this name"}

// A file and the console never replace each other's source.
var (
	consoleNameConflict = declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: "an item added in the console already has this name"}
	fileNameConflict    = declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: "an item declared in a file already has this name"}
	idConflict          = declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: "another source already has this id"}
)

func invalid(err error) declarative.Result {
	return declarative.Result{Outcome: declarative.OutcomeInvalid, Message: err.Error()}
}

// Apply projects a TriggerSource. Item.Secret is the signing secret
// `keelgate apply` read. A new resource UID or a changed provider recreates the
// source with a new id and webhook path.
func (s *SourceService) Apply(ctx context.Context, item declarative.Item) (declarative.Result, error) {
	want, secret, err := s.declaredSource(item)
	if err != nil {
		return invalid(err), nil
	}
	// Before any delete, so that a refusal leaves the source that holds the name.
	if refused, idErr := s.checkItemID(ctx, item); idErr != nil || refused.Outcome != "" {
		return refused, idErr
	}
	want.ID = item.ID
	stored, err := s.repo.GetSourceByName(ctx, item.TenantID, item.Name)
	switch {
	case errors.Is(err, ErrSourceNotFound):
	case err != nil:
		return declarative.Result{}, err
	case stored.Source != declarative.SourceDeclared:
		return nameConflict, nil
	case declarative.IsConsoleUID(stored.ResourceUID) && !declarative.IsConsoleUID(item.UID):
		return consoleNameConflict, nil
	case !declarative.IsConsoleUID(stored.ResourceUID) && declarative.IsConsoleUID(item.UID):
		return fileNameConflict, nil
	case stored.ResourceUID != item.UID || stored.Provider != want.Provider:
		if err = s.deleteSource(ctx, stored); err != nil {
			return declarative.Result{}, err
		}
	default:
		return s.updateDeclaredSource(ctx, stored, want, secret)
	}
	return s.createDeclaredSource(ctx, want, secret)
}

// createDeclaredSource seals the secret into want and inserts it.
func (s *SourceService) createDeclaredSource(ctx context.Context, want *WebhookSource, secret string) (declarative.Result, error) {
	var err error
	if want.SecretCiphertext, err = s.sealSecret(secret); err != nil {
		return declarative.Result{}, err
	}
	if err = s.insertSource(ctx, want); errors.Is(err, ErrSourceNameTaken) {
		return nameConflict, nil
	} else if err != nil {
		return declarative.Result{}, err
	}
	return declarative.Result{Outcome: declarative.OutcomeProjected, ID: want.ID, Ready: true}, nil
}

// checkItemID refuses an id an item names that is no UUID or that another
// source holds. An item without an id passes.
func (s *SourceService) checkItemID(ctx context.Context, item declarative.Item) (declarative.Result, error) {
	if item.ID == "" {
		return declarative.Result{}, nil
	}
	if _, err := uuid.Parse(item.ID); err != nil {
		return invalid(fmt.Errorf("%w: id must be a UUID", ErrValidation)), nil
	}
	switch other, err := s.repo.GetSourceByID(ctx, item.ID); {
	case errors.Is(err, ErrSourceNotFound):
	case err != nil:
		return declarative.Result{}, err
	case other.TenantID != item.TenantID || other.Name != item.Name:
		return idConflict, nil
	}
	return declarative.Result{}, nil
}

// declaredSource builds the source a TriggerSource declares and checks it and
// its secret with the API's source checks.
func (s *SourceService) declaredSource(item declarative.Item) (*WebhookSource, string, error) {
	var spec v1alpha1.TriggerSourceSpec
	if err := json.Unmarshal(item.Spec, &spec); err != nil {
		return nil, "", fmt.Errorf("%w: spec: %w", ErrValidation, err)
	}
	want := &WebhookSource{
		TenantID: item.TenantID, Name: item.Name, Provider: spec.Provider, Enabled: spec.Enabled,
		Source: declarative.SourceDeclared, ResourceUID: item.UID, Repository: item.Repository, Integration: item.Integration,
	}
	if spec.Config != nil && len(spec.Config.Raw) > 0 {
		if err := json.Unmarshal(spec.Config.Raw, &want.Config); err != nil {
			return nil, "", fmt.Errorf("%w: config must be an object", ErrValidation)
		}
	}
	if err := s.validateSourceCreate(item.Name, spec.Provider, want.Config); err != nil {
		return nil, "", err
	}
	adapter, err := s.registry.ForSource(*want)
	if err != nil {
		return nil, "", err
	}
	if _, signed := tokenTrustOf(adapter); signed {
		if len(item.Secret) > 0 {
			return nil, "", fmt.Errorf("%w: a source that verifies a signed token takes no signingSecretRef", ErrValidation)
		}
		return want, "", nil
	}
	secret, err := suppliedSecret(string(item.Secret))
	if err != nil {
		return nil, "", err
	}
	if checker, ok := adapter.(secretChecker); ok {
		if err := checker.CheckSuppliedSecret(secret); err != nil {
			if !errors.Is(err, ErrValidation) {
				err = fmt.Errorf("%w: %w", ErrValidation, err)
			}
			return nil, "", err
		}
	}
	return want, secret, nil
}

// updateDeclaredSource writes a changed secret, enablement or config over the stored source.
func (s *SourceService) updateDeclaredSource(ctx context.Context, stored, want *WebhookSource, secret string) (declarative.Result, error) {
	projected := declarative.Result{Outcome: declarative.OutcomeProjected, ID: stored.ID, Ready: true}
	var err error
	current := ""
	if stored.SecretCiphertext != "" {
		if current, err = s.cipher.decrypt(stored.SecretCiphertext); err != nil {
			return declarative.Result{}, fmt.Errorf("decrypt signing secret: %w", err)
		}
	}
	if current == secret && stored.Enabled == want.Enabled && stored.Repository == want.Repository &&
		stored.Integration == want.Integration && reflect.DeepEqual(stored.Config, want.Config) {
		return projected, nil
	}
	// Sealing again only when the secret changed keeps secret_rotated_at on the real rotation.
	if current != secret {
		if stored.SecretCiphertext, err = s.sealSecret(secret); err != nil {
			return declarative.Result{}, err
		}
	}
	stored.Enabled, stored.Config, stored.Repository, stored.Integration = want.Enabled, want.Config, want.Repository, want.Integration
	return projected, s.repo.UpdateSource(ctx, stored)
}

// Delete deletes the declared source with the name, as the API deletes a
// source. A missing source is not an error.
func (s *SourceService) Delete(ctx context.Context, tenantID, name string) error {
	stored, err := s.repo.GetSourceByName(ctx, tenantID, name)
	if errors.Is(err, ErrSourceNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if stored.Source != declarative.SourceDeclared {
		return nil
	}
	return s.deleteSource(ctx, stored)
}

// List lists the tenant's declared sources.
func (s *SourceService) List(ctx context.Context, tenantID string) ([]declarative.Declared, error) {
	return s.repo.ListDeclaredSources(ctx, tenantID)
}

// Apply projects a Trigger. Agent and source ids come from Item.Refs. It
// provisions a new trigger through the API's create path without the caller
// checks. It updates an existing one in place, replacing the grant when the
// agent, the source or the candidates change. A new resource UID, kind or
// target kind recreates the trigger.
func (s *TriggerService) Apply(ctx context.Context, item declarative.Item) (declarative.Result, error) {
	var spec v1alpha1.TriggerSpec
	if err := json.Unmarshal(item.Spec, &spec); err != nil {
		return invalid(fmt.Errorf("%w: spec: %w", ErrValidation, err)), nil
	}
	if item.Import != nil {
		if missing, err := s.importSource(ctx, &item, &spec); err != nil || missing != "" {
			return declarative.Result{Outcome: declarative.OutcomeInvalid, Message: missing}, err
		}
	}
	req := triggerRequest(item.Name, spec)
	if err := validateTriggerCreate(req); err != nil {
		return invalid(err), nil
	}
	req, slugs, missing := resolveRefs(req, item.Refs)
	if missing != "" {
		return declarative.Result{Outcome: declarative.OutcomePending, Message: missing}, nil
	}
	if refused := s.importCeiling(item, req, slugs); refused != "" {
		return declarative.Result{Outcome: declarative.OutcomeInvalid, Message: refused}, nil
	}
	taken, err := s.takeName(ctx, item, req.Name)
	if refused, ok := errors.AsType[declarative.TakeOverRefused](err); ok {
		return refused.Refused(), nil
	}
	if errors.Is(err, ErrAPINameTaken) {
		return nameConflict, nil
	}
	if err != nil {
		return declarative.Result{}, err
	}
	t, err := s.applyDeclared(ctx, item, req, spec.Enabled, taken, refsBinder(item, slugs))
	if err != nil && taken {
		err = errors.Join(err, s.repo.ReleaseTriggers(ctx, item.TenantID, item.UID))
	}
	return appliedResult(t, spec.Source, err)
}

// takeName makes a trigger of the console the item's, when its import may take it over. It is ErrAPINameTaken when the console
// holds the name and nobody agreed, or says why the trigger stays.
func (s *TriggerService) takeName(ctx context.Context, item declarative.Item, name string) (taken bool, err error) {
	// Another trigger of the console may share the name of one that was taken over.
	if _, err = s.repo.GetDeclaredTrigger(ctx, item.TenantID, name); !errors.Is(err, ErrTriggerNotFound) {
		return false, err
	}
	held, err := s.repo.APITriggersNamed(ctx, item.TenantID, name)
	if err != nil {
		return false, err
	}
	if item.Import == nil || item.Import.TakeOver == nil {
		if len(held) > 0 {
			return false, ErrAPINameTaken
		}
		return false, nil
	}
	over := *item.Import.TakeOver
	if !slices.Contains(held, over.ID) {
		return false, notHeld(over, len(held))
	}
	t, err := s.repo.GetTrigger(ctx, item.TenantID, over.ID)
	if err != nil {
		return false, err
	}
	if err = s.checkTakeOver(ctx, item, t); err != nil {
		return false, err
	}
	err = s.repo.TakeOverTrigger(ctx, t, item.UID)
	return err == nil, err
}

// notHeld says why there is nothing to take over, nil when the item is to be made. held is how many others have the name.
func notHeld(over declarative.TakeOver, held int) error {
	switch {
	case over.ID == "" && held > 1:
		return declarative.TakeOverTwins
	case held > 0:
		return declarative.TakeOverOther
	case over.State != "":
		return declarative.TakeOverGone
	}
	return nil
}

// checkTakeOver holds the item to the trigger as it was when it went into a repository, and to the rights of the person who
// approved the import where the trigger is now.
func (s *TriggerService) checkTakeOver(ctx context.Context, item declarative.Item, t *Trigger) error {
	state := item.Import.TakeOver.State
	if state != "" && t.TargetKind == TargetKindMessage && t.FactoryID != declarative.ImportOf(item.UID) {
		return declarative.TakeOverMoved
	}
	if !mayTakeOver(item, t) {
		return declarative.TakeOverForeign
	}
	if state == "" {
		return nil
	}
	now, err := s.exported(ctx, t)
	if err == nil && now.State != state {
		err = declarative.TakeOverChanged
	}
	return err
}

// mayTakeOver reports whether the person who approved the import may write the trigger where it is: every trigger, or those of
// each agent that it starts. Their right in the factory of the import covers what starts only agents of the import.
func mayTakeOver(item declarative.Item, t *Trigger) bool {
	ceiling, id := item.Import.Ceiling, declarative.ImportOf(item.UID)
	if policy.AnyScopeCovers(ceiling, "triggers:write") {
		return true
	}
	own := id != "" && policy.AnyScopeCovers(ceiling, policy.FactoryScope(id, policy.FactoryTriggersWrite))
	paths := t.scopePaths()
	for _, path := range paths {
		ours := path[0] == "factories" && path[1] == id || path[0] == "agents" && item.Refs[declarative.RefAgent(path[1])] != ""
		if own && ours {
			continue
		}
		if !policy.AnyScopeCovers(ceiling, "triggers:"+strings.Join(path, ":")+":write") {
			return false
		}
	}
	return len(paths) > 0
}

func appliedResult(t *Trigger, source string, err error) (declarative.Result, error) {
	switch {
	case errors.Is(err, errOtherWriter):
		return declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: errOtherWriter.Error()}, nil
	case errors.Is(err, ErrSourceNotFound):
		return declarative.Result{Outcome: declarative.OutcomePending, Message: fmt.Sprintf("TriggerSource %q is not projected", source)}, nil
	case errors.Is(err, ErrAgentProvisioning):
		return declarative.Result{Outcome: declarative.OutcomePending, Message: err.Error()}, nil
	case errors.Is(err, ErrValidation):
		return invalid(err), nil
	case errors.Is(err, ErrAPINameTaken):
		return nameConflict, nil
	case err != nil:
		return declarative.Result{}, err
	}
	// A trigger without a source never fires.
	return declarative.Result{Outcome: declarative.OutcomeProjected, ID: t.ID, Ready: !t.SourceMissing}, nil
}

func (s *TriggerService) applyDeclared(ctx context.Context, item declarative.Item, req CreateTriggerRequest, enabled, taken bool, bind binder) (*Trigger, error) {
	t, principal, scopes, err := s.buildTrigger(ctx, item.TenantID, req, bind)
	if err != nil {
		return nil, err
	}
	t.Enabled, t.Source, t.ResourceUID, t.Repository = enabled, declarative.SourceDeclared, item.UID, item.Repository
	t.Imported = declarative.IsRepositoryUID(item.UID)
	stored, err := s.repo.GetDeclaredTrigger(ctx, item.TenantID, t.Name)
	switch {
	case errors.Is(err, ErrTriggerNotFound):
		if item.Import != nil && item.Import.StartDisabled {
			t.Enabled = false
		}
	case err != nil:
		return nil, err
	case !declarative.SameWriter(stored.ResourceUID, item.UID):
		return nil, errOtherWriter
	case taken && (stored.Kind != t.Kind || stored.TargetKind != t.TargetKind):
		// Its place would be taken by a new trigger, without the history that the person was promised.
		return nil, fmt.Errorf("%w: the console has a trigger with this name that starts in another way (%s). Rename or delete one of them", ErrValidation, stored.Kind)
	case stored.ResourceUID != item.UID || stored.Kind != t.Kind || stored.TargetKind != t.TargetKind:
		if err = s.deleteTrigger(ctx, stored); err != nil {
			return nil, err
		}
		t.Enabled = keptEnabled(item, stored, t)
	default:
		t.Enabled = keptEnabled(item, stored, t)
		return s.updateDeclared(ctx, stored, t, principal, scopes)
	}
	return s.provisionTrigger(ctx, t, principal, scopes)
}

// keptEnabled is whether next is on in the place of stored. A trigger of an import is on when both the console and the
// repository have it on: a sync never turns one on, and `enabled: false` in the repository turns it off.
func keptEnabled(item declarative.Item, stored, next *Trigger) bool {
	if item.Import != nil {
		return stored.Enabled && next.Enabled
	}
	return next.Enabled
}

// errOtherWriter reports a name that a declared trigger of another writer holds.
var errOtherWriter = errors.New("another file or import already has a trigger with this name")

// importSource names the trigger source of the integration that an imported trigger names. `keelgate apply` does it for
// its own. missing says why there is none.
func (s *TriggerService) importSource(ctx context.Context, item *declarative.Item, spec *v1alpha1.TriggerSpec) (missing string, err error) {
	if spec.Integration == "" && spec.Source == "" {
		return "", nil
	}
	sources, err := s.repo.ListSources(ctx, item.TenantID)
	if err != nil {
		return "", err
	}
	for _, src := range sources {
		if spec.Integration != "" && src.Integration == spec.Integration || spec.Integration == "" && src.Name == spec.Source {
			spec.Source, spec.Integration = src.Name, ""
			refs := maps.Clone(item.Refs)
			if refs == nil {
				refs = map[string]string{}
			}
			refs[declarative.RefSource(src.Name)] = src.ID
			item.Refs = refs
			return "", nil
		}
	}
	return fmt.Sprintf("there is no integration or trigger source %q", cmp.Or(spec.Integration, spec.Source)), nil
}

// importCeiling says which scopes a trigger would use that the person who approved the import did not hold. An item of
// `keelgate apply` has no terms and no ceiling.
func (s *TriggerService) importCeiling(item declarative.Item, req CreateTriggerRequest, slugs map[string]string) string {
	terms := item.Import
	if terms == nil {
		return ""
	}
	if req.ScheduleConfig.command() != "" {
		// An approval lists rights, and a command is not one of them.
		return "an import from a repository cannot set spec.schedule.command"
	}
	var wanted []string
	// Who manages the factory of the import may write its triggers, which start the agents of the same factory.
	if id := declarative.ImportOf(item.UID); id == "" || !policy.AnyScopeCovers(terms.Ceiling, policy.FactoryScope(id, policy.FactoryTriggersWrite)) {
		wanted = append(wanted, "triggers:write")
	}
	for _, slug := range slices.Sorted(maps.Values(slugs)) {
		wanted = append(wanted, "agents:runs:"+slug+":write")
	}
	if req.Kind == KindEvent {
		wanted = append(wanted, eventsReadScopes...)
	}
	if m := req.Message; m != nil {
		entry, ok := slackIntegration(s.messages.integrations, item.TenantID, m.Integration)
		if !ok {
			entry = registeredIntegration{Name: m.Integration}
		}
		wanted = append(wanted, postScope(entry))
		if over := terms.Limit.OverTrigger(entry.Name, entry.Connection, ""); len(over) > 0 {
			return policy.FactoryLimitError(over).Error()
		}
	}
	if req.Routing != nil {
		wanted = append(wanted, routedCallerScopes(req.Routing)...)
	}
	missing := policy.Uncovered(terms.Ceiling, wanted)
	if len(missing) == 0 {
		return ""
	}
	return "the person who approved the import does not hold: " + strings.Join(missing, ", ")
}

// refsBinder binds the agents named in a Trigger's refs. An Agent's name is its slug.
func refsBinder(item declarative.Item, slugs map[string]string) binder {
	var limit *policy.FactoryLimit
	if item.Import != nil {
		limit = item.Import.Limit
	}
	return func(_ context.Context, agentTypeID string) (*agentsclient.AgentType, error) {
		slug, ok := slugs[agentTypeID]
		if !ok {
			return nil, fmt.Errorf("%w: agent type %q is not resolved", ErrValidation, agentTypeID)
		}
		return &agentsclient.AgentType{ID: agentTypeID, TenantID: item.TenantID, Slug: slug, FactoryLimit: limit}, nil
	}
}

// updateDeclared writes a declared trigger's spec over its row. The grant is
// replaced when its scopes changed or the trigger moved to another source,
// which is how a sourceless trigger is re-linked.
func (s *TriggerService) updateDeclared(ctx context.Context, stored, t *Trigger, principal string, scopes []string) (*Trigger, error) {
	t.ID, t.PrincipalID, t.GrantID, t.GrantIDSvc = stored.ID, stored.PrincipalID, stored.GrantID, stored.GrantIDSvc
	// The write lands only on the row read here. A conflict fails this apply, and
	// the next one reads the row again.
	t.UpdatedAt = stored.UpdatedAt
	if t.Kind != KindWebhook {
		principal = stored.PrincipalID
	}
	keep, err := s.keepsGrant(ctx, stored, t, scopes)
	if err != nil {
		return nil, err
	}
	if keep && sameDeclared(stored, t) {
		return stored, nil
	}
	var oldGrant *string
	if !keep {
		var grantID string
		grantID, err = s.policy.CreateGrant(ctx, t.TenantID, string(token.PrincipalTypeService), principal, scopes, nil, false)
		if err != nil {
			return nil, grantCreateError(err, t.Routing, t.AgentSlug)
		}
		oldGrant, t.GrantID = stored.GrantID, &grantID
	}
	if err = s.repo.UpdateDeclaredTrigger(ctx, t); err != nil {
		if !keep {
			s.rollbackGrants(ctx, t.ID, []string{*t.GrantID})
		}
		return nil, err
	}
	if oldGrant != nil {
		deleteGrantsBestEffort(ctx, s.policy, s.logger, "failed to revoke a declared trigger's replaced grant",
			[]string{*oldGrant}, logging.Field{Key: "trigger_id", Value: t.ID})
	}
	// Waiting fires of a trigger the resource turned off are dropped as an API disable drops them.
	if stored.Enabled && !t.Enabled && s.admission != nil {
		_, _ = s.admission.Drain(ctx, *stored, "the trigger was disabled while this fire was waiting")
	}
	return s.readBackTrigger(ctx, t), nil
}

// keepsGrant reports whether the stored grant still serves the declared trigger. One that sends a message has none.
func (s *TriggerService) keepsGrant(ctx context.Context, stored, t *Trigger, scopes []string) (bool, error) {
	if t.TargetKind == TargetKindMessage {
		return true, nil
	}
	if stored.SourceID != t.SourceID {
		return false, nil
	}
	return s.grantHolds(ctx, stored.GrantID, scopes)
}

// sameDeclared reports whether the stored row already holds every field the
// resource declares, so an unchanged resync writes nothing.
func sameDeclared(stored, t *Trigger) bool {
	want := *t
	want.CreatedAt, want.UpdatedAt, want.PendingCount = stored.CreatedAt, stored.UpdatedAt, stored.PendingCount
	want.ConsecutiveFailures, want.AutoPausedAt, want.SourceMissing = stored.ConsecutiveFailures, stored.AutoPausedAt, stored.SourceMissing
	if stored.AutoPausedAt != nil {
		want.Enabled = stored.Enabled
	}
	// Candidates are read back in id order.
	if want.Routing != nil {
		r := *want.Routing
		r.Candidates = slices.Sorted(slices.Values(r.Candidates))
		r.Router = r.routerKind()
		want.Routing = &r
	}
	return reflect.DeepEqual(&want, stored)
}

// Delete deletes the declared trigger with the name, as the API deletes a
// trigger. A missing trigger is not an error.
func (s *TriggerService) Delete(ctx context.Context, tenantID, name string) error {
	stored, err := s.repo.GetDeclaredTrigger(ctx, tenantID, name)
	if errors.Is(err, ErrTriggerNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.deleteTrigger(ctx, stored)
}

// Holder says who holds the trigger's name.
func (s *TriggerService) Holder(ctx context.Context, tenantID, name string) (declarative.Holding, error) {
	stored, err := s.repo.GetDeclaredTrigger(ctx, tenantID, name)
	if err == nil {
		return declarative.Holding{Exists: true, ID: stored.ID, Source: declarative.SourceDeclared, UID: stored.ResourceUID}, nil
	}
	if !errors.Is(err, ErrTriggerNotFound) {
		return declarative.Holding{}, err
	}
	ids, err := s.repo.APITriggersNamed(ctx, tenantID, name)
	if err != nil || len(ids) == 0 {
		return declarative.Holding{}, err
	}
	held := declarative.Holding{Exists: true, Source: declarative.SourceAPI}
	if len(ids) == 1 {
		held.ID = ids[0]
	}
	return held, nil
}

// Release makes the import's triggers API-built.
func (s *TriggerService) Release(ctx context.Context, tenantID, uids string) error {
	return s.repo.ReleaseTriggers(ctx, tenantID, uids)
}

// List lists the tenant's declared triggers.
func (s *TriggerService) List(ctx context.Context, tenantID string) ([]declarative.Declared, error) {
	return s.repo.ListDeclaredTriggers(ctx, tenantID)
}

// resolveRefs replaces the Agent and TriggerSource names in req with the ids
// in refs. slugs maps each agent id to its name. missing names the first absent ref.
func resolveRefs(req CreateTriggerRequest, refs map[string]string) (CreateTriggerRequest, map[string]string, string) {
	slugs := map[string]string{}
	id := func(name string) (string, bool) {
		v, ok := refs[declarative.RefAgent(name)]
		if ok {
			slugs[v] = name
		}
		return v, ok
	}
	if req.Kind == KindWebhook {
		src, ok := refs[declarative.RefSource(req.SourceID)]
		if !ok {
			return req, nil, fmt.Sprintf("TriggerSource %q is not resolved", req.SourceID)
		}
		req.SourceID = src
	}
	if req.TargetKind == TargetKindMessage {
		return req, slugs, ""
	}
	if req.Routing == nil {
		v, ok := id(req.AgentTypeID)
		if !ok {
			return req, nil, fmt.Sprintf("Agent %q is not resolved", req.AgentTypeID)
		}
		req.AgentTypeID = v
		return req, slugs, ""
	}
	routing := *req.Routing
	routing.Candidates = make([]string, len(req.Routing.Candidates))
	for i, name := range req.Routing.Candidates {
		v, ok := id(name)
		if !ok {
			return req, nil, fmt.Sprintf("Agent %q is not resolved", name)
		}
		routing.Candidates[i] = v
	}
	if routing.FallbackAgentTypeID != nil {
		v, ok := id(*routing.FallbackAgentTypeID)
		if !ok {
			return req, nil, fmt.Sprintf("Agent %q is not resolved", *routing.FallbackAgentTypeID)
		}
		routing.FallbackAgentTypeID = &v
	}
	req.Routing = &routing
	return req, slugs, ""
}

// triggerRequest is the API create request a Trigger declares, with resource
// names where the API takes ids.
func triggerRequest(name string, spec v1alpha1.TriggerSpec) CreateTriggerRequest {
	req := CreateTriggerRequest{
		Kind:           spec.Kind,
		SourceID:       spec.Source,
		Name:           name,
		AgentTypeID:    spec.Agent,
		EventType:      spec.EventType,
		MatchCondition: spec.Match,
		MatchContains:  spec.MatchContains,
		PromptTemplate: spec.PromptTemplate,
		IgnoreOwnRuns:  spec.IgnoreOwnRuns,
		AdmissionSettings: AdmissionSettings{
			MaxParallel:      spec.MaxParallel,
			Overflow:         spec.Overflow,
			MaxQueueDepth:    spec.MaxQueueDepth,
			TimeoutSeconds:   spec.TimeoutSeconds,
			DedupeEnabled:    spec.DedupeEnabled,
			AutopauseEnabled: spec.AutopauseEnabled,
			IdleTimeoutSecs:  spec.IdleTimeoutSecs,
			RunAgainOnLoss:   spec.RunAgainOnLoss,
		},
	}
	if req.Kind == "" {
		req.Kind = KindWebhook
	}
	// An empty map reads back as none, so it is stored as none.
	if len(req.MatchContains) == 0 {
		req.MatchContains = nil
	}
	if r := spec.SenderRestriction; r != nil {
		req.SenderRestriction = &SenderRestriction{IDs: r.IDs, Roles: r.Roles}
	}
	if c := spec.Coalesce; c != nil {
		req.Coalesce = &CoalesceConfig{Key: c.Key, WindowSeconds: int(c.WindowSeconds)}
	}
	req.AlertOver = spec.AlertOver
	if s := spec.Schedule; s != nil {
		req.ScheduleConfig = &ScheduleConfig{CronExpression: s.CronExpression, Timezone: s.Timezone, CatchUp: s.CatchUp, CommandTimeoutSeconds: s.CommandTimeoutSeconds}
		if s.Command != "" {
			req.ScheduleConfig.Command = new(s.Command)
		}
	}
	if m := spec.Manual; m != nil && len(m.Inputs) > 0 {
		req.ManualConfig = &ManualConfig{}
		for _, in := range m.Inputs {
			req.ManualConfig.Inputs = append(req.ManualConfig.Inputs, InputField{
				Name: in.Name, Type: in.Type, Label: in.Label, Description: in.Description,
				Required: in.Required, Default: in.Default, Choices: in.Choices,
			})
		}
	}
	if m := spec.Message; m != nil {
		req.TargetKind = TargetKindMessage
		req.Message = &MessageRequest{Channel: MessageSlack, Integration: m.Slack.Integration, SlackChannel: m.Slack.Channel}
	}
	if rt := spec.Routing; rt != nil {
		req.TargetKind = TargetKindRouted
		req.Routing = &RoutingConfig{
			Candidates: slices.Clone(rt.Candidates),
			Model:      rt.Model.Family + "/" + rt.Model.Name,
			Router:     rt.Router,
			Multiple:   rt.Multiple,
			Confidence: rt.Confidence,
			JoinRuns:   rt.JoinRuns,
			JoinKey:    rt.JoinKey,
		}
		if rt.Fallback != "" {
			req.Routing.FallbackAgentTypeID = new(rt.Fallback)
		}
	}
	return req
}
