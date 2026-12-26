package agents

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/quantity"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

// ── Environments ────────────────────────────────────────────────────────────

// ErrInvalidEnvironment is returned when an environment is malformed. Handlers map it to a 400.
var ErrInvalidEnvironment = errors.New("invalid environment")

// ErrEnvironmentSlugTaken is returned when an environment slug collides within a
// tenant. Handlers map it to a 409.
var ErrEnvironmentSlugTaken = errors.New("environment slug already taken")

// ErrEnvironmentInUse is returned when an environment attached to an agent is
// deleted. Handlers map it to a 409.
var ErrEnvironmentInUse = errors.New("environment is attached to an agent")

// DefaultEnvironmentName is the slug of the built-in environment of an agent with none attached.
const DefaultEnvironmentName = "default"

// defaultEnvironmentDisplayName is the built-in environment's name for people.
const defaultEnvironmentDisplayName = "Default"

// EnvironmentSize is a sandbox's CPU, memory and local disk, as quantities such as 4Gi.
type EnvironmentSize struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
	Disk   string `json:"disk"`
}

// EnvironmentSizes are the install's default and maximum environment sizes.
type EnvironmentSizes struct {
	Default EnvironmentSize `json:"default"`
	Max     EnvironmentSize `json:"max"`
}

// Validate checks the default is a size and fits the maximum. An empty maximum dimension is automatic.
func (s EnvironmentSizes) Validate() error {
	if err := s.Max.withDefaults(s.Default).positive(); err != nil {
		return fmt.Errorf("maximum environment %w", err)
	}
	if err := s.Default.within(s.Max); err != nil {
		return fmt.Errorf("default environment %w", err)
	}
	return nil
}

// Environment is a prepackaged sandbox: a SandboxImage, a size, and the egress hosts and connectors its agents may use.
type Environment struct {
	ID       string `json:"id"`
	TenantID string `json:"tenant_id"`
	// Slug is what agents select the environment by. It never changes after create.
	Slug string `json:"slug"`
	// Name is the environment's name for people.
	Name        string `json:"name"`
	Description string `json:"description"`
	// SandboxImage names a SandboxImage of the tenant. keelgate-base is the base image.
	SandboxImage string          `json:"sandbox_image"`
	Size         EnvironmentSize `json:"size"`
	EgressHosts  []string        `json:"egress_hosts"`
	Connectors   []Connector     `json:"connectors"`
	// Software is what every sandbox of the environment starts with, Variables are plain settings and SetupScript
	// prepares the home folder.
	Software    []software.Selection `json:"software"`
	Variables   []software.Variable  `json:"variables"`
	SetupScript string               `json:"setup_script"`
	// Fit, SoftwareMemory, AgentGuide and OutdatedSoftware are read from the catalog and the server, not stored.
	// SoftwareMemory is the memory of the services in bytes, and AgentGuide what an agent is told about the software.
	Fit              *Fit               `json:"fit,omitempty"`
	SoftwareMemory   int64              `json:"software_memory_bytes"`
	AgentGuide       string             `json:"agent_guide,omitempty"`
	OutdatedSoftware []OutdatedSoftware `json:"outdated_software,omitempty"`
	// Usage is what the runs of the last 30 days used, once there were enough of them.
	Usage *EnvironmentUsage `json:"usage,omitempty"`
	// FailedSetups is how many of the last outcomes of the setup script, one for each agent and person, are a failure. It is
	// left out when they could not be read.
	FailedSetups *int `json:"failed_setups,omitempty"`
	// Source is declarative.SourceAPI or SourceDeclared. A declared row is read-only through the API.
	Source string `json:"source"`
	// ResourceUID is the UID of the Environment resource a declared row projects.
	ResourceUID string `json:"-"`
	// ResourceGeneration is the resource generation the declared row last applied.
	ResourceGeneration int64 `json:"-"`
	// Repository is the repository that drives a declared row, if its resource names one.
	Repository string    `json:"repository,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`

	// holdImage asks the write to lock the row of SandboxImage, which a registered image has, so that a delete of
	// the image at the same time is seen.
	holdImage bool
}

// DefaultEnvironment is the environment of an agent with none attached. It runs
// the base image at the default size with no egress or connectors.
func DefaultEnvironment(size EnvironmentSize, product string) Environment {
	return Environment{
		Slug:         DefaultEnvironmentName,
		Name:         defaultEnvironmentDisplayName,
		Description:  si.BaseDescription(product),
		SandboxImage: si.BaseName,
		Size:         size,
		EgressHosts:  []string{},
		Connectors:   []Connector{},
		Software:     []software.Selection{},
		Variables:    []software.Variable{},
	}
}

// Validate checks the environment is well-formed and its size within maxSize.
func (e Environment) Validate(maxSize EnvironmentSize) error {
	if strings.TrimSpace(e.Name) == "" {
		return fmt.Errorf("environment name must not be empty")
	}
	if strings.TrimSpace(e.Slug) == "" {
		return fmt.Errorf("environment slug must not be empty")
	}
	if !isDNS1123Label(e.SandboxImage) {
		return fmt.Errorf("sandbox_image %q: must be lowercase letters, digits and hyphens, and at most 63 characters", e.SandboxImage)
	}
	if err := e.Size.within(maxSize); err != nil {
		return err
	}
	if err := (Connectivity{Mode: ConnectivityWhitelist, Hosts: e.EgressHosts}).Validate(); err != nil {
		return err
	}
	return ValidateConnectors(e.Connectors)
}

// within checks each dimension is a positive quantity no larger than its maximum.
func (s EnvironmentSize) within(maxSize EnvironmentSize) error {
	if err := s.positive(); err != nil {
		return err
	}
	for _, d := range []struct{ name, value, limit string }{
		{"cpu", s.CPU, maxSize.CPU},
		{"memory", s.Memory, maxSize.Memory},
		{"disk", s.Disk, maxSize.Disk},
	} {
		q, _ := parseSize(d.name, d.value)
		if limit, err := parseSize(d.name, d.limit); err == nil && q > limit {
			return fmt.Errorf("size.%s %s is above the maximum %s", d.name, d.value, d.limit)
		}
	}
	return nil
}

// positive checks each dimension is a quantity greater than zero.
func (s EnvironmentSize) positive() error {
	for _, d := range []struct{ name, value string }{{"cpu", s.CPU}, {"memory", s.Memory}, {"disk", s.Disk}} {
		q, err := parseSize(d.name, d.value)
		if err != nil {
			return fmt.Errorf("size.%s %q is not a quantity", d.name, d.value)
		}
		if q <= 0 {
			return fmt.Errorf("size.%s must be greater than zero", d.name)
		}
	}
	return nil
}

// withDefaults fills each empty dimension from def.
func (s EnvironmentSize) withDefaults(def EnvironmentSize) EnvironmentSize {
	if s.CPU == "" {
		s.CPU = def.CPU
	}
	if s.Memory == "" {
		s.Memory = def.Memory
	}
	if s.Disk == "" {
		s.Disk = def.Disk
	}
	return s
}

// EgressScopes compiles the environment's egress hosts into egress:<host>:connect scopes.
func (e Environment) EgressScopes() []string {
	return Connectivity{Mode: ConnectivityWhitelist, Hosts: e.EgressHosts}.EgressScopes()
}

// ── Request types ──────────────────────────────────────────────────────────

// EnvironmentRequest is the create and update payload. An update replaces every field except the slug.
// The tenant comes from the verified claims, and an empty size dimension takes the install default.
// A create without a slug derives one from the name, and an update without one keeps the stored slug.
type EnvironmentRequest struct {
	ID           string          `json:"-"`
	Slug         string          `json:"slug"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	SandboxImage string          `json:"sandbox_image"`
	Size         EnvironmentSize `json:"size"`
	EgressHosts  []string        `json:"egress_hosts"`
	Connectors   []Connector     `json:"connectors"`

	Software    []software.Selection `json:"software"`
	Variables   []software.Variable  `json:"variables"`
	SetupScript string               `json:"setup_script"`
}

// ── Service ────────────────────────────────────────────────────────────────

// EnvironmentServiceConfig holds runtime parameters for EnvironmentService.
type EnvironmentServiceConfig struct {
	EnvironmentSizes EnvironmentSizes
	// CurrentSizes returns the sizes of the moment, which the console may change. Nil keeps EnvironmentSizes.
	CurrentSizes func() EnvironmentSizes
	// Server returns what the server can give, which decides the largest size. Nil knows nothing of it.
	Server func() ServerFigures
	// Catalog is the software an environment may name. Nil is the catalog of this release.
	Catalog *software.Catalog
	// SoftwarePolicy returns what the administrator decided about the catalog. Nil turns nothing off.
	SoftwarePolicy func() SoftwarePolicy
	// TeamServices adds the services of a tenant to the catalog. Nil has none.
	TeamServices teamCatalog
}

// TenantNamespaceFn returns the tenant ID, the key of the tenant's sandbox images. ListSandboxImages calls it.
func (EnvironmentServiceConfig) TenantNamespaceFn(tenantID string) string { return tenantID }

// environmentStore is the storage the environment service uses.
type environmentStore interface {
	CreateEnvironment(ctx context.Context, env Environment) error
	GetEnvironment(ctx context.Context, tenantID, id string) (*Environment, error)
	ListEnvironments(ctx context.Context, tenantID string) ([]Environment, error)
	UpdateEnvironment(ctx context.Context, env Environment) error
	DeleteEnvironment(ctx context.Context, tenantID, id string) error
}

// agentsByEnvironment lists the agents an environment is attached to.
type agentsByEnvironment interface {
	grantAgents
	ListAgentTypesByEnvironment(ctx context.Context, tenantID, environmentID string) ([]AgentType, error)
}

// sandboxImageLookup reads a tenant's SandboxImage.
type sandboxImageLookup interface {
	SandboxImage(ctx context.Context, tenantID, name string) (*si.SandboxImage, error)
}

// sandboxImageReader reads and lists a tenant's SandboxImages.
type sandboxImageReader interface {
	sandboxImageLookup
	SandboxImages(ctx context.Context, tenantID string) ([]si.SandboxImage, error)
}

// grantReconciler recompiles an agent's policy grant.
type grantReconciler interface {
	EnsureAgentGrant(ctx context.Context, at AgentType) error
}

// agentWriteChecker authorizes an environment edit as a write to an attached agent.
type agentWriteChecker interface {
	checkEnvironmentEdit(ctx context.Context, at AgentType, env Environment) error
}

// EnvironmentService manages environment CRUD and recompiles the grants of
// every agent an edited environment is attached to.
type EnvironmentService struct {
	repo   environmentStore
	agents agentsByEnvironment
	images sandboxImageReader
	grants grantReconciler
	writes agentWriteChecker
	cfg    EnvironmentServiceConfig
	logger logging.Logger
	// authoring can lock a tenant to its declarative resources.
	authoring authoringSwitch
	// host tells which images need no download. Nil reports none.
	host imageHost
	// softwareHost tells which software is downloaded. Nil cannot tell.
	softwareHost softwareHost
	// usage reads what runs used, and setupRecords and setupVolumes what setup scripts kept. Nil has none.
	usage        usageReader
	setupRecords environmentSetupStore
	setupVolumes setupRemover
	setupRuns    setupOutputReader
	// resolver checks connector actions against their adapters; nil skips it.
	resolver *ScopeResolver
}

// SetScopeResolver installs the resolver that checks connector actions.
func (s *EnvironmentService) SetScopeResolver(r *ScopeResolver) { s.resolver = r }

// NewEnvironmentService constructs an EnvironmentService.
func NewEnvironmentService(
	repo environmentStore,
	agents agentsByEnvironment,
	images sandboxImageReader,
	grants grantReconciler,
	writes agentWriteChecker,
	authoring authoringSwitch,
	cfg EnvironmentServiceConfig,
	logger logging.Logger,
) *EnvironmentService {
	return &EnvironmentService{repo: repo, agents: agents, images: images, grants: grants, writes: writes, authoring: authoring, cfg: cfg, logger: logger}
}

// CreateEnvironment registers a new environment for the caller's tenant.
func (s *EnvironmentService) CreateEnvironment(ctx context.Context, req EnvironmentRequest) (*Environment, error) {
	ctx, span := agentsTracer.Start(ctx, "agents.CreateEnvironment")
	defer span.End()

	env := s.fromRequest(tenantFromContext(ctx), uuid.NewString(), req)
	if err := refuseAPIWrite(ctx, s.authoring, env.TenantID, declarative.SourceAPI); err != nil {
		return nil, err
	}
	env.Source, env.ResourceUID, env.ResourceGeneration, env.Repository = sourceFor(ctx)
	if env.Slug == "" {
		env.Slug = deriveSlug(env.Name)
	}
	if !isDNS1123Label(env.Slug) {
		return nil, fmt.Errorf("%w: slug %q is not a name; supply a slug of lowercase letters, digits and hyphens",
			ErrInvalidEnvironment, env.Slug)
	}
	if err := s.validate(ctx, &env); err != nil {
		return nil, err
	}
	if err := s.repo.CreateEnvironment(ctx, env); err != nil {
		if errors.Is(err, ErrEnvironmentSlugTaken) {
			return nil, ErrEnvironmentSlugTaken
		}
		observability.RecordFailure(span, err, errSpanCreateEnvironment)
		return nil, fmt.Errorf("create environment: %w", err)
	}
	s.describe(&env, s.listCatalog(ctx, env.TenantID))
	return &env, nil
}

// GetEnvironment returns an environment by ID, tenant-scoped from ctx.
func (s *EnvironmentService) GetEnvironment(ctx context.Context, id string) (*Environment, error) {
	env, err := s.repo.GetEnvironment(ctx, tenantFromContext(ctx), id)
	if err != nil {
		return nil, err
	}
	s.describe(env, s.listCatalog(ctx, env.TenantID))
	s.addUsage(ctx, env.TenantID, env)
	return env, nil
}

// ListEnvironments returns all environments for the caller's tenant.
func (s *EnvironmentService) ListEnvironments(ctx context.Context) ([]Environment, error) {
	envs, err := s.repo.ListEnvironments(ctx, tenantFromContext(ctx))
	if err != nil {
		return nil, err
	}
	catalog := s.listCatalog(ctx, tenantFromContext(ctx))
	all := make([]*Environment, len(envs))
	for i := range envs {
		s.describe(&envs[i], catalog)
		all[i] = &envs[i]
	}
	s.addUsage(ctx, tenantFromContext(ctx), all...)
	return envs, nil
}

// Sizes are the default and maximum environment sizes in force: those set, bounded by what the server can run.
func (s *EnvironmentService) Sizes() EnvironmentSizes { return ResolveSizes(s.setSizes(), s.server()) }

// SizeReport is the sizes in force with the presets and the server's figures.
func (s *EnvironmentService) SizeReport() SizeReport { return sizeReport(s.setSizes(), s.server()) }

// setSizes are the sizes a file or the console set.
func (s *EnvironmentService) setSizes() EnvironmentSizes {
	if s.cfg.CurrentSizes != nil {
		return s.cfg.CurrentSizes()
	}
	return s.cfg.EnvironmentSizes
}

func (s *EnvironmentService) server() ServerFigures {
	if s.cfg.Server == nil {
		return ServerFigures{}
	}
	return s.cfg.Server()
}

// UpdateEnvironment replaces an environment's fields and recompiles the grants
// of the agents it is attached to.
func (s *EnvironmentService) UpdateEnvironment(ctx context.Context, req EnvironmentRequest) (*Environment, error) {
	ctx, span := agentsTracer.Start(ctx, "agents.UpdateEnvironment",
		trace.WithAttributes(observability.EnvironmentIDKey.String(req.ID)))
	defer span.End()

	tenantID := tenantFromContext(ctx)
	existing, err := s.repo.GetEnvironment(ctx, tenantID, req.ID)
	if err != nil {
		return nil, err
	}
	if err = refuseAPIWrite(ctx, s.authoring, tenantID, existing.Source); err != nil {
		return nil, err
	}
	env := s.fromRequest(tenantID, existing.ID, req)
	env.Source, env.ResourceUID, env.ResourceGeneration, env.Repository = existing.Source, existing.ResourceUID, existing.ResourceGeneration, existing.Repository
	// A recreated resource takes over the row of the one it replaces.
	if d, ok := declaredFromContext(ctx); ok {
		env.ResourceUID, env.ResourceGeneration, env.Repository = d.resourceUID, d.generation, d.repository
	}
	if env.Slug == "" {
		env.Slug = existing.Slug
	}
	if env.Slug != existing.Slug {
		return nil, fmt.Errorf("%w: slug cannot change after create", ErrInvalidEnvironment)
	}
	env.CreatedAt = existing.CreatedAt
	if err = s.validate(ctx, &env); err != nil {
		return nil, err
	}
	// The edit rewrites every attached agent's grant. It needs the authority to write each of those agents.
	affected, err := s.agents.ListAgentTypesByEnvironment(ctx, tenantID, env.ID)
	if err != nil {
		return nil, fmt.Errorf("list agents for environment: %w", err)
	}
	for _, at := range affected {
		if err = s.writes.checkEnvironmentEdit(ctx, at, env); err != nil {
			return nil, fmt.Errorf("attached agent %q: %w", at.Slug, err)
		}
	}
	if err = s.repo.UpdateEnvironment(ctx, env); err != nil {
		observability.RecordFailure(span, err, errSpanUpdateEnvironment)
		return nil, fmt.Errorf("update environment: %w", err)
	}
	s.reReconcileAgents(ctx, affected)
	s.describe(&env, s.listCatalog(ctx, env.TenantID))
	return &env, nil
}

// DeleteEnvironment removes an environment no agent has attached.
func (s *EnvironmentService) DeleteEnvironment(ctx context.Context, id string) error {
	ctx, span := agentsTracer.Start(ctx, "agents.DeleteEnvironment",
		trace.WithAttributes(observability.EnvironmentIDKey.String(id)))
	defer span.End()

	tenantID := tenantFromContext(ctx)
	existing, err := s.repo.GetEnvironment(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if err = refuseAPIWrite(ctx, s.authoring, tenantID, existing.Source); err != nil {
		return err
	}
	err = s.repo.DeleteEnvironment(ctx, tenantID, id)
	switch {
	case err == nil:
		// What its script kept has no use any more. The sweep removes what stays behind here.
		if clearErr := s.clearSetups(ctx, *existing); clearErr != nil {
			s.logger.Warn(ctx, "removing the setup results of a deleted environment failed",
				logging.Field{Key: "error", Value: clearErr.Error()})
		}
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrEnvironmentInUse):
		return err
	default:
		observability.RecordFailure(span, err, errSpanDeleteEnvironment)
		return fmt.Errorf("delete environment: %w", err)
	}
}

func (s *EnvironmentService) fromRequest(tenantID, id string, req EnvironmentRequest) Environment {
	connectors := req.Connectors
	if connectors == nil {
		connectors = []Connector{}
	}
	// A request that names no image gets the base image.
	image := strings.TrimSpace(req.SandboxImage)
	if image == "" {
		image = si.BaseName
	}
	return Environment{
		ID:           id,
		TenantID:     tenantID,
		Slug:         strings.TrimSpace(req.Slug),
		Name:         strings.TrimSpace(req.Name),
		Description:  req.Description,
		SandboxImage: image,
		Size:         req.Size.withDefaults(s.Sizes().Default),
		EgressHosts:  trimNonEmpty(req.EgressHosts),
		Connectors:   connectors,
		Software:     append([]software.Selection{}, req.Software...),
		Variables:    append([]software.Variable{}, req.Variables...),
		SetupScript:  req.SetupScript,
	}
}

// validate checks the fields and that the named SandboxImage is valid.
func (s *EnvironmentService) validate(ctx context.Context, env *Environment) error {
	if err := env.Validate(s.Sizes().Max); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidEnvironment, err)
	}
	if err := s.checkExtras(ctx, env); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidEnvironment, err)
	}
	if s.resolver != nil {
		if err := s.resolver.ValidateConnectorActions(ctx, env.TenantID, env.Connectors); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidEnvironment, err)
		}
	}
	img, err := usableSandboxImage(ctx, s.images, env.TenantID, env.SandboxImage, ErrInvalidEnvironment, ErrInvalidEnvironment)
	if err != nil {
		return err
	}
	env.holdImage = !img.Builtin
	return nil
}

// usableSandboxImage returns the named SandboxImage when it is registered and valid.
// A missing or rejected image wraps unusable, and an image not validated yet wraps pending.
func usableSandboxImage(ctx context.Context, images sandboxImageLookup, tenantID, name string, unusable, pending error) (*si.SandboxImage, error) {
	img, err := images.SandboxImage(ctx, tenantID, name)
	if errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("%w: sandbox image %q is not registered", unusable, name)
	}
	if err != nil {
		return nil, fmt.Errorf("look up sandbox image %q: %w", name, err)
	}
	switch {
	case img.Valid():
		return img, nil
	case img.Rejected():
		return nil, fmt.Errorf("%w: sandbox image %q is not valid: %s", unusable, name, sandboxImageProblem(img))
	default:
		return nil, fmt.Errorf("%w: sandbox image %q is not validated yet: %s", pending, name, sandboxImageProblem(img))
	}
}

// sandboxImageProblem is the reason a SandboxImage is not valid. A
// success message from an earlier image does not count.
func sandboxImageProblem(img *si.SandboxImage) string {
	for _, c := range img.Status.Conditions {
		if c.Type == si.ConditionValid && c.Status == dv1.ConditionFalse && c.Message != "" {
			return c.Message
		}
	}
	return "the current image has not been validated"
}

// reReconcileAgents recompiles each agent's grant in the background. An
// environment edit does not wait on policy-service round trips.
func (s *EnvironmentService) reReconcileAgents(ctx context.Context, ats []AgentType) {
	if len(ats) == 0 {
		return
	}
	detachedCtx := trace.ContextWithRemoteSpanContext(context.Background(), trace.SpanContextFromContext(ctx))
	go func() {
		for _, at := range ats {
			if err := withLiveAgent(detachedCtx, s.agents, at.ID, s.grants.EnsureAgentGrant); err != nil {
				s.logger.Warn(detachedCtx, "re-reconcile agent grant after environment change failed",
					logging.Field{Key: "agent_type_id", Value: at.ID},
					logging.Field{Key: "error", Value: err.Error()},
				)
			}
		}
	}()
}

// deriveSlug lowercases name, turns each run of characters other than a-z and 0-9
// into one hyphen and trims the ends. It matches the dashboard's rule for ASCII names.
func deriveSlug(name string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if hyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			hyphen = false
			b.WriteRune(r)
			continue
		}
		hyphen = true
	}
	return b.String()
}

// trimNonEmpty trims each string and drops the empties.
func trimNonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// parseSize reads one dimension of an environment size: CPU in thousandths of a CPU, memory and disk in bytes.
func parseSize(dimension, value string) (int64, error) {
	if dimension == "cpu" {
		return quantity.ParseMilli(value)
	}
	return quantity.Parse(value)
}
