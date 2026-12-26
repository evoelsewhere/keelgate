package agents

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	inference "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

// Graders written in the console. The rules, the versions,
// the regrade and the grading grant are those of the applier.

const (
	maxGraderText = 4096

	errCodeInvalidGrader     = "invalid_grader"
	errCodeModelForbidden    = "model_forbidden"
	errCodeModelCannotGrade  = "model_cannot_grade"
	errCodeModelsUnavailable = "models_unavailable"

	// reconcileInterval is how often every tenant's grading grant is set to its Graders' models, and reconcileRetry
	// how soon again after a failure.
	reconcileInterval = 10 * time.Minute
	reconcileRetry    = 30 * time.Second
)

var errGraderVersion = errors.New("the Grader changed since it was read; reload it and try again")

// consoleGraderStore is what the console Graders need of the rows.
type consoleGraderStore interface {
	graderGrantStore
	GetGraderByName(ctx context.Context, tenantID, name string) (*Grader, error)
	InsertConsoleGrader(ctx context.Context, g Grader, versionSpec []byte) (*Grader, error)
	UpdateConsoleGrader(ctx context.Context, g Grader, versionSpec []byte) (*Grader, error)
	DeleteConsoleGrader(ctx context.Context, tenantID, name string) error
	graderTenants(ctx context.Context) ([]string, error)
	graderVersionSpec(ctx context.Context, version string) ([]byte, error)
}

// GradingModels lists the models of a capability which a bearer may use. *inference.Client implements it.
type GradingModels interface {
	ModelsByCapability(ctx context.Context, bearer, capability string) ([]inference.DecisionModel, error)
}

// tenantLister lists the tenants of the registry.
type tenantLister interface {
	TenantIDs() []string
}

// ConsoleGraders creates, replaces and deletes the Graders of the console.
type ConsoleGraders struct {
	agents    *AgentTypeService
	store     consoleGraderStore
	principal graderGrant
	models    GradingModels // nil without an inference gateway
	authz     *Authz
	logger    logging.Logger
}

// NewConsoleGraders returns the service of the console Graders. agents decides who may change an agent's Graders.
func NewConsoleGraders(agents *AgentTypeService, store consoleGraderStore, principal graderGrant, models GradingModels,
	authz *Authz, logger logging.Logger,
) *ConsoleGraders {
	return &ConsoleGraders{agents: agents, store: store, principal: principal, models: models, authz: authz, logger: logger}
}

// GraderBody is the content of a Grader in the form the read API returns it.
type GraderBody struct {
	// Name is read by a create only.
	Name        string `json:"name,omitempty"`
	Description string `json:"description"`
	// Model is family/name.
	Model string `json:"model"`
	// MinPassRate is a percent. Null means the Grader has no minimum.
	MinPassRate *int `json:"min_pass_rate"`
	// Threshold is null for the default band.
	Threshold   *ThresholdView       `json:"threshold"`
	AppliesWhen string               `json:"applies_when,omitempty"`
	Questions   []GraderQuestionBody `json:"questions"`
	// Version is the revision a replace is made on.
	Version int64 `json:"revision,omitempty"`
}

// GraderQuestionBody is one question of a GraderBody.
type GraderQuestionBody struct {
	Name      string         `json:"name"`
	Type      string         `json:"type"`
	Question  string         `json:"question"`
	Expect    *bool          `json:"expect,omitempty"`
	Options   []AnswerOption `json:"options,omitempty"`
	Levels    []AnswerOption `json:"levels,omitempty"`
	Accept    []string       `json:"accept,omitempty"`
	SkipOn    []string       `json:"skip_on,omitempty"`
	Threshold *ThresholdView `json:"threshold,omitempty"`
}

// GraderDefinition is a saved Grader without its results.
type GraderDefinition struct {
	GraderBody
	// ContentVersion is the hash the grades name.
	ContentVersion string `json:"version"`
	Origin         string `json:"origin"`
}

// GraderModel is a model a Grader of the caller can ask.
type GraderModel struct {
	Model       string `json:"model"`
	DisplayName string `json:"display_name"`
	// Kind is "decision" for a model that answers with probabilities, and "chat" for one that states its confidence.
	Kind string `json:"kind"`
}

// GraderProblem is one rule a body breaks. Question is the question's position in the request, or null for a field of
// the Grader.
type GraderProblem struct {
	Question *int   `json:"question"`
	Name     string `json:"name,omitempty"`
	Field    string `json:"field"`
	Message  string `json:"message"`
}

func invalidGrader(problems ...GraderProblem) error {
	message := "the Grader is not valid"
	if len(problems) > 0 {
		message = problems[0].Message
	}
	return unprocessable(errCodeInvalidGrader, message, map[string]any{"errors": problems})
}

// loadAgentForGraderWrite loads an agent whose Graders the caller may change: the same checks an edit of the agent's
// settings runs, except that an agent of a file can have Graders of the console.
func (s *AgentTypeService) loadAgentForGraderWrite(ctx context.Context, id string) (*AgentType, error) {
	ctx, span := agentsTracer.Start(ctx, "agents.WriteGrader", trace.WithAttributes(observability.AgentIDKey.String(id)))
	defer span.End()
	at, err := s.loadAgentTypeForWrite(ctx, id, span)
	if err != nil {
		return nil, err
	}
	if at.IsDeleted() {
		return nil, ErrNotFound
	}
	if !s.authoring.APIAuthoringEnabled(at.TenantID) {
		return nil, declarative.ErrAPIAuthoringDisabled
	}
	if at.State == AgentTypeStateDeleting {
		return nil, fmt.Errorf("%w: the agent is being deleted", ErrConflict)
	}
	if err := s.checkCeiling(ctx, *at, s.scopeResolver()); err != nil {
		return nil, err
	}
	return at, nil
}

// CanWrite reports whether the caller may change the Graders of the agent. An error of the check reads as no.
func (s *ConsoleGraders) CanWrite(ctx context.Context, agentTypeID string) bool {
	_, err := s.agents.loadAgentForGraderWrite(ctx, agentTypeID)
	return err == nil
}

// checkModelUse reports whether the caller may call the model family/name.
func (a *Authz) checkModelUse(ctx context.Context, family, name string) (bool, error) {
	r, err := a.eval.Check(ctx, policy.CheckInput{
		Claims:       claimsFromContext(ctx),
		Delegation:   policy.DelegationFromContext(ctx),
		ResourceType: "inference",
		PathSegments: []string{family, name},
		Action:       "use",
	})
	if err != nil {
		return false, fmt.Errorf("authz check model use: %w", err)
	}
	return r.Allow, nil
}

// Models lists the models a Grader of the agent can ask: those that can grade and that the caller may use.
func (s *ConsoleGraders) Models(ctx context.Context, agentTypeID string) ([]GraderModel, error) {
	if _, err := s.agents.loadAgentForGraderWrite(ctx, agentTypeID); err != nil {
		return nil, err
	}
	return s.gradingModels(ctx)
}

// gradingModels lists the decision models and then the chat models. A model that is both is asked as a decision model.
func (s *ConsoleGraders) gradingModels(ctx context.Context) ([]GraderModel, error) {
	ctx, span := agentsTracer.Start(ctx, "agents.GraderModels")
	defer span.End()

	unavailable := &api.APIError{Code: errCodeModelsUnavailable, Message: "The models cannot be listed now; try again.", StatusCode: 502}
	if s.models == nil {
		return nil, unavailable
	}
	out := []GraderModel{}
	for _, kind := range []string{inference.CapabilityDecision, inference.CapabilityChat} {
		models, err := s.models.ModelsByCapability(ctx, callerBearerFromContext(ctx), kind)
		if errors.Is(err, inference.ErrModelsForbidden) {
			return nil, api.ForbiddenError(api.ErrCodeForbidden, "choosing a model needs the inference:list scope", nil)
		}
		if err != nil {
			s.logger.Warn(ctx, "cannot list the models that can grade",
				logging.Field{Key: "kind", Value: kind}, logging.Field{Key: "error", Value: err.Error()})
			return nil, unavailable
		}
		for _, m := range models {
			if !slices.ContainsFunc(out, func(listed GraderModel) bool { return listed.Model == m.ID }) {
				out = append(out, GraderModel{Model: m.ID, DisplayName: m.DisplayName, Kind: kind})
			}
		}
	}
	return out, nil
}

// checkModel refuses a model the caller may not use, and, when it is new to the Grader, one that cannot grade.
func (s *ConsoleGraders) checkModel(ctx context.Context, model v1.ModelRef, isNew bool) error {
	allowed, err := s.authz.checkModelUse(ctx, model.Family, model.Name)
	if err != nil {
		return err
	}
	id := model.Family + "/" + model.Name
	if !allowed {
		return api.ForbiddenError(errCodeModelForbidden,
			"a Grader of this model needs the "+modelUseScope(model.Family, model.Name)+" scope", map[string]any{"field": "model"})
	}
	if !isNew {
		return nil
	}
	models, err := s.gradingModels(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(models, func(m GraderModel) bool { return m.Model == id }) {
		return unprocessable(errCodeModelCannotGrade, fmt.Sprintf("%s cannot grade: choose a decision model or a chat model", id), map[string]any{"field": "model"})
	}
	return nil
}

func answersOfBody(in []AnswerOption) []v1.GraderAnswer {
	if len(in) == 0 {
		return nil
	}
	out := make([]v1.GraderAnswer, len(in))
	for i, a := range in {
		out[i] = v1.GraderAnswer{Name: a.Name, Description: a.Description}
	}
	return out
}

func thresholdOfBody(t *ThresholdView) *v1.Threshold {
	if t == nil {
		return nil
	}
	return &v1.Threshold{Pass: t.Pass, Fail: t.Fail}
}

func copyNonEmpty(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	return slices.Clone(in)
}

// spec is the body as the resource's spec, for the agent named agent.
func (b GraderBody) spec(agent string) v1.GraderSpec {
	spec := v1.GraderSpec{Agent: agent, Description: b.Description, AppliesWhen: b.AppliesWhen, Threshold: defaultThreshold}
	spec.Model.Family, spec.Model.Name, _ = strings.Cut(b.Model, "/")
	if t := thresholdOfBody(b.Threshold); t != nil {
		spec.Threshold = *t
	}
	if b.MinPassRate != nil {
		spec.MinPassRate = strconv.Itoa(*b.MinPassRate) + "%"
	}
	for _, q := range b.Questions {
		spec.Questions = append(spec.Questions, v1.GraderQuestion{
			Name: q.Name, Type: q.Type, Question: q.Question, Expect: q.Expect, Options: answersOfBody(q.Options),
			Levels: answersOfBody(q.Levels), Accept: copyNonEmpty(q.Accept), SkipOn: copyNonEmpty(q.SkipOn), Threshold: thresholdOfBody(q.Threshold),
		})
	}
	return spec
}

// questionPath is a resource path of one question, such as spec.questions[2].options[0].name.
var questionPath = regexp.MustCompile(`^spec\.questions\[(\d+)\]\.?(.*)$`)

// resourceFields maps the field names of the resource to those of the body.
var resourceFields = strings.NewReplacer("metadata.name", "name", "spec.", "", "minPassRate", "min_pass_rate",
	"appliesWhen", "applies_when", "skipOn", "skip_on", "model.family", "model", "model.name", "model")

// graderProblems turns the errors of the resource's Validate into problems that name a question and a field.
func graderProblems(err error, b GraderBody) []GraderProblem {
	text := strings.TrimPrefix(err.Error(), v1.ErrInvalid.Error()+": ")
	var out []GraderProblem
	for line := range strings.SplitSeq(text, "; ") {
		path, message, ok := strings.Cut(line, ": ")
		if !ok {
			path, message = "", line
		}
		p := GraderProblem{Message: resourceFields.Replace(line)}
		if m := questionPath.FindStringSubmatch(path); m != nil {
			i, _ := strconv.Atoi(m[1])
			p.Question, p.Field, p.Message = &i, resourceFields.Replace(m[2]), resourceFields.Replace(message)
			if i < len(b.Questions) {
				p.Name = b.Questions[i].Name
			}
		} else {
			p.Field = resourceFields.Replace(path)
		}
		out = append(out, p)
	}
	return out
}

// ruleProblem turns a rule of normalizeGrader into a problem.
func ruleProblem(err error, b GraderBody) GraderProblem {
	var qErr *graderQuestionError
	if !errors.As(err, &qErr) {
		return GraderProblem{Message: resourceFields.Replace(err.Error())}
	}
	message := qErr.err.Error()
	p := GraderProblem{Name: qErr.question, Message: resourceFields.Replace(message)}
	if i := slices.IndexFunc(b.Questions, func(q GraderQuestionBody) bool { return q.Name == qErr.question }); i >= 0 {
		p.Question = &i
	}
	switch {
	case strings.Contains(message, "skipOn"):
		p.Field = "skip_on"
	case strings.HasPrefix(message, "accept"):
		p.Field = "accept"
	case strings.HasPrefix(message, "option"):
		p.Field = "options"
	case strings.HasPrefix(message, "level"):
		p.Field = "levels"
	}
	return p
}

// compile checks a body by the rules a file is checked by.
func (b GraderBody) compile(name, agent string) (compiledGrader, error) {
	var none compiledGrader
	spec := b.spec(agent)
	resource := v1.Grader{ObjectMeta: v1.ObjectMeta{Name: name}, Spec: spec}
	if err := resource.Validate(); err != nil {
		return none, invalidGrader(graderProblems(err, b)...)
	}
	if len(b.Description) > maxGraderText || len(b.AppliesWhen) > maxGraderText {
		return none, invalidGrader(GraderProblem{Field: "description", Message: "the text is too long"})
	}
	c, err := compileGrader(spec)
	if errors.Is(err, ErrInvalidGrader) {
		return none, invalidGrader(ruleProblem(err, b))
	}
	return c, err
}

// definitionOf is the saved Grader g with the compiled content c.
func definitionOf(g Grader, c compiledGrader) GraderDefinition {
	view := func(t *v1.Threshold) *ThresholdView {
		if t == nil {
			return nil
		}
		return &ThresholdView{Pass: t.Pass, Fail: t.Fail}
	}
	options := func(in []v1.GraderAnswer) []AnswerOption {
		var out []AnswerOption
		for _, a := range in {
			out = append(out, AnswerOption{Name: a.Name, Description: a.Description})
		}
		return out
	}
	out := GraderDefinition{
		GraderBody: GraderBody{
			Name: g.Name, Description: g.Description, Model: c.spec.Model.Family + "/" + c.spec.Model.Name, MinPassRate: g.MinPassRate,
			Threshold: view(&c.spec.Threshold), AppliesWhen: c.spec.AppliesWhen, Version: g.Version,
		},
		ContentVersion: g.CurrentVersion, Origin: originConsole,
	}
	for _, q := range c.spec.Questions {
		out.Questions = append(out.Questions, GraderQuestionBody{
			Name: q.Name, Type: q.Type, Question: q.Question, Expect: q.Expect, Options: options(q.Options),
			Levels: options(q.Levels), Accept: q.Accept, SkipOn: q.SkipOn, Threshold: view(q.Threshold),
		})
	}
	return out
}

// narrow sets the grant to the saved Graders. A failure leaves the write standing: the next write or the reconcile
// narrows it.
func (s *ConsoleGraders) narrow(ctx context.Context, tenantID string) {
	if err := narrowGraderGrant(ctx, s.store, s.principal, tenantID); err != nil {
		s.logger.Error(ctx, "cannot narrow the grading grant; it is tried again",
			logging.Field{Key: "tenant", Value: tenantID}, logging.Field{Key: "error", Value: err.Error()})
	}
}

// write runs a write of a Grader that asks model between the widening and the narrowing of the grant.
func (s *ConsoleGraders) write(ctx context.Context, tenantID string, model v1.ModelRef, write func(ctx context.Context) error) error {
	err := writeWithGraderGrant(ctx, s.store, s.principal, tenantID, modelUseScope(model.Family, model.Name), write)
	s.narrow(ctx, tenantID)
	if errors.Is(err, policyclient.ErrScopeNotInVocabulary) {
		return unprocessable(errCodeModelCannotGrade, "this model is not known to the policy service yet; try again", map[string]any{"field": "model"})
	}
	return err
}

// held returns the Grader of the agent named name when it is of the console.
func (s *ConsoleGraders) held(ctx context.Context, at *AgentType, name string) (*Grader, error) {
	g, err := s.store.GetGraderByName(ctx, at.TenantID, name)
	if err != nil {
		return nil, err
	}
	if g.AgentTypeID != at.ID {
		return nil, ErrNotFound
	}
	if g.Origin != originConsole {
		return nil, api.ConflictError(api.ErrCodeManagedByResource, "this Grader is declared in a file; change the file instead", nil)
	}
	return g, nil
}

// Create adds a Grader to the agent.
func (s *ConsoleGraders) Create(ctx context.Context, principalID, agentTypeID string, body GraderBody) (GraderDefinition, error) {
	var none GraderDefinition
	at, err := s.agents.loadAgentForGraderWrite(ctx, agentTypeID)
	if err != nil {
		return none, err
	}
	c, err := body.compile(body.Name, at.Slug)
	if err != nil {
		return none, err
	}
	prev, err := s.store.GetGraderByName(ctx, at.TenantID, body.Name)
	switch {
	case errors.Is(err, ErrNotFound):
	case err != nil:
		return none, err
	case prev.Origin != originConsole:
		return none, api.ConflictError(api.ErrCodeManagedByResource, "a Grader of a file holds this name", map[string]any{"field": "name"})
	default:
		return none, graderExists()
	}
	if err = s.checkModel(ctx, c.spec.Model, true); err != nil {
		return none, err
	}
	g := Grader{
		TenantID: at.TenantID, Name: body.Name, AgentTypeID: at.ID, Description: c.spec.Description, MinPassRate: c.minPassRate,
		CurrentVersion: c.version, ResourceUID: consoleUIDPrefix + uuid.NewString(), CreatedBy: principalID,
	}
	var stored *Grader
	err = s.write(ctx, at.TenantID, c.spec.Model, func(ctx context.Context) error {
		var insertErr error
		stored, insertErr = s.store.InsertConsoleGrader(ctx, g, c.versionSpec)
		return insertErr
	})
	if errors.Is(err, ErrGraderNameHeld) {
		return none, graderExists()
	}
	if err != nil {
		return none, err
	}
	return definitionOf(*stored, c), nil
}

func graderExists() error {
	return api.ConflictError(api.ErrCodeResourceExists, "a Grader with this name already exists", map[string]any{"field": "name"})
}

// Replace replaces the content of a Grader for the revision the person saw. Its name stays.
func (s *ConsoleGraders) Replace(ctx context.Context, principalID, agentTypeID, name string, body GraderBody) (GraderDefinition, error) {
	var none GraderDefinition
	at, err := s.agents.loadAgentForGraderWrite(ctx, agentTypeID)
	if err != nil {
		return none, err
	}
	g, err := s.held(ctx, at, name)
	if err != nil {
		return none, err
	}
	if body.Version != g.Version {
		return none, errGraderVersion
	}
	c, err := body.compile(name, at.Slug)
	if err != nil {
		return none, err
	}
	stored, err := s.storedModel(ctx, g.CurrentVersion)
	if err != nil {
		return none, err
	}
	if err = s.checkModel(ctx, c.spec.Model, stored != c.spec.Model.Family+"/"+c.spec.Model.Name); err != nil {
		return none, err
	}
	next := *g
	next.Description, next.MinPassRate, next.CurrentVersion, next.UpdatedBy = c.spec.Description, c.minPassRate, c.version, principalID
	if sameContent(*g, next) {
		return definitionOf(*g, c), nil
	}
	var out *Grader
	err = s.write(ctx, at.TenantID, c.spec.Model, func(ctx context.Context) error {
		var updateErr error
		out, updateErr = s.store.UpdateConsoleGrader(ctx, next, c.versionSpec)
		return updateErr
	})
	if err != nil {
		return none, err
	}
	return definitionOf(*out, c), nil
}

func sameContent(a, b Grader) bool {
	return a.Description == b.Description && a.CurrentVersion == b.CurrentVersion &&
		(a.MinPassRate == nil) == (b.MinPassRate == nil) && (a.MinPassRate == nil || *a.MinPassRate == *b.MinPassRate)
}

// storedModel is the model the version asks.
func (s *ConsoleGraders) storedModel(ctx context.Context, version string) (string, error) {
	raw, err := s.store.graderVersionSpec(ctx, version)
	if err != nil {
		return "", err
	}
	v, err := parseGraderVersion(raw)
	if err != nil {
		return "", err
	}
	return v.modelName(), nil
}

// Delete deletes a Grader of the agent with its grades.
func (s *ConsoleGraders) Delete(ctx context.Context, agentTypeID, name string) error {
	at, err := s.agents.loadAgentForGraderWrite(ctx, agentTypeID)
	if err != nil {
		return err
	}
	if _, err = s.held(ctx, at, name); err != nil {
		return err
	}
	err = s.store.WithGrantLock(ctx, graderGrantLockKey(at.TenantID), func(ctx context.Context) error {
		return s.store.DeleteConsoleGrader(ctx, at.TenantID, name)
	})
	if err != nil {
		return err
	}
	s.narrow(ctx, at.TenantID)
	return nil
}

// StartReconcile sets every tenant's grading grant to the models of its Graders, now and then again until ctx ends.
// It narrows a grant a write could not narrow, also after the tenant's last Grader went.
func (s *ConsoleGraders) StartReconcile(ctx context.Context, tenants tenantLister) {
	for {
		wait := reconcileInterval
		if !s.reconcile(ctx, tenants) {
			wait = reconcileRetry
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// reconcile reports whether every tenant's grant was set.
func (s *ConsoleGraders) reconcile(ctx context.Context, tenants tenantLister) bool {
	withGraders, err := s.store.graderTenants(ctx)
	if err != nil {
		s.logger.Error(ctx, "cannot list the tenants with Graders", logging.Field{Key: "error", Value: err.Error()})
		return false
	}
	all := map[string]bool{}
	for _, id := range append(withGraders, tenants.TenantIDs()...) {
		all[id] = true
	}
	ok := true
	for _, id := range slices.Sorted(maps.Keys(all)) {
		if err := narrowGraderGrant(ctx, s.store, s.principal, id); err != nil {
			ok = false
			s.logger.Warn(ctx, "cannot set the grading grant",
				logging.Field{Key: "tenant", Value: id}, logging.Field{Key: "error", Value: err.Error()})
		}
	}
	return ok
}
