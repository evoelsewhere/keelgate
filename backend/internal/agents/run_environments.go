package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/quantity"
)

// ErrEnvironmentNotAttached rejects an environment the run's agent does not have.
var ErrEnvironmentNotAttached = errors.New("environment is not attached to this agent")

// ErrEnvironmentSwitch rejects provisioning into another environment while the
// run's sandbox is alive. replace_environment switches.
var ErrEnvironmentSwitch = errors.New("the run's sandbox runs in another environment")

// ErrEnvironmentRequired rejects a replacement that names no environment.
var ErrEnvironmentRequired = errors.New("environment is required")

// ErrSandboxImageUnavailable means the environment's SandboxImage is missing or rejected.
var ErrSandboxImageUnavailable = errors.New("sandbox image unavailable")

// ErrEnvironmentUnfit means the server cannot run the environment, or its software left the catalog.
var ErrEnvironmentUnfit = errors.New("environment cannot run here")

// errSandboxImagePending means the current image has not been validated yet. A later attempt can succeed.
var errSandboxImagePending = errors.New("sandbox image not validated yet")

// Span statuses of the sandbox provisioning steps.
var (
	errLoadRun             = errors.New("load run and agent type")
	errResolveEnvironment  = errors.New("resolve environment")
	errResolveSandboxImage = errors.New("resolve sandbox image")
	errProvisionSandbox    = errors.New("provision sandbox container")
)

// failSpan records err on span with a static status and returns err.
func failSpan(span trace.Span, status, err error) error {
	observability.RecordFailure(span, err, status)
	return err
}

// runEnvironmentStore is what sandbox provisioning reads environments from and
// where it records the environment of a run's current sandbox.
type runEnvironmentStore interface {
	environmentLookup
	SetRunEnvironment(ctx context.Context, runID string, environmentID *string) error
}

// eventSandboxEnvironment records which environment and image a sandbox started in.
const eventSandboxEnvironment = "sandbox_environment"

// RunEnvironment is the agent's view of one environment a run may use.
type RunEnvironment struct {
	Slug        string          `json:"slug"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Image       string          `json:"image"`
	Size        EnvironmentSize `json:"size"`
	Default     bool            `json:"default"`
	Current     bool            `json:"current"`
	// Software names the environment's software with its versions, empty without any.
	Software string `json:"software,omitempty"`
}

// agentEnvironments lists the environments the agent may use, default first.
// An agent with none attached has the built-in default.
func (s *RunService) agentEnvironments(ctx context.Context, at AgentType) ([]Environment, error) {
	if len(at.Environments) == 0 {
		size := s.cfg.DefaultEnvironmentSize
		if s.cfg.CurrentEnvironmentSize != nil {
			size = s.cfg.CurrentEnvironmentSize()
		}
		return []Environment{DefaultEnvironment(size, s.cfg.Brand.ProductName())}, nil
	}
	envs, err := s.envs.ListEnvironmentsByIDs(ctx, at.TenantID, environmentIDs(at.Environments))
	if err != nil {
		return nil, fmt.Errorf("load environments: %w", err)
	}
	if len(envs) != len(at.Environments) {
		return nil, fmt.Errorf("load environments: %w", ErrNotFound)
	}
	return envs, nil
}

// pickEnvironment chooses the environment for a sandbox. The one with slug comes
// first, then the run's current one, then the agent's default.
func pickEnvironment(envs []Environment, slug, current string) (Environment, error) {
	if slug != "" {
		slugs := make([]string, 0, len(envs))
		for _, e := range envs {
			if e.Slug == slug {
				return e, nil
			}
			slugs = append(slugs, e.Slug)
		}
		return Environment{}, fmt.Errorf("%w: %q; this agent has %s", ErrEnvironmentNotAttached, slug, strings.Join(slugs, ", "))
	}
	for _, e := range envs {
		if e.ID == current {
			return e, nil
		}
	}
	return envs[0], nil
}

// recordedEnvironment is the environment the run record names. It is "" for the built-in default.
func recordedEnvironment(run Run) string {
	if run.EnvironmentID == nil {
		return ""
	}
	return *run.EnvironmentID
}

// currentEnvironment is the environment ID of the run's sandbox, "" for the built-in default.
// A live sandbox's own label wins because a provision that timed out mid-start can leave the record stale.
func (s *RunService) currentEnvironment(ctx context.Context, run Run) (id string, live bool, err error) {
	sandboxEnv, live, err := s.runtime.SandboxEnvironment(ctx, run.ID, run.TenantID)
	if err != nil || live {
		return sandboxEnv, live, err
	}
	return recordedEnvironment(run), false, nil
}

// imagePreparer brings an image to the host before a sandbox starts from it, when the start alone cannot.
type imagePreparer interface {
	PrepareImage(ctx context.Context, tenantID, name string)
}

// sandboxSpec resolves the environment's image to its pinned digest. A missing
// or invalid SandboxImage cannot start a sandbox.
func (s *RunService) sandboxSpec(ctx context.Context, tenantID string, env Environment) (SandboxSpec, error) {
	img, err := usableSandboxImage(ctx, s.images, tenantID, env.SandboxImage, ErrSandboxImageUnavailable, errSandboxImagePending)
	if err != nil {
		return SandboxSpec{}, err
	}
	if p, ok := s.images.(imagePreparer); ok {
		p.PrepareImage(ctx, tenantID, env.SandboxImage)
	}
	spec := SandboxSpec{
		EnvironmentID: env.ID,
		Environment:   env.Slug,
		Image:         img.PinnedRef(),
		Size:          env.Size,
		Variables:     env.Variables,
		SetupScript:   env.SetupScript,
		Access:        environmentAccessKey{Hosts: env.EgressHosts, Connectors: env.Connectors},
	}
	catalog, err := s.cfg.tenantCatalog(ctx, tenantID)
	if err != nil {
		return SandboxSpec{}, err
	}
	spec.Catalog = &catalog
	if spec.Software, err = catalog.Resolve(env.Software); err != nil {
		return SandboxSpec{}, fmt.Errorf("%w: %q: %w", ErrEnvironmentUnfit, env.Slug, err)
	}
	// Said here, so that a server that shrank is not reported as having no room.
	if s.cfg.Server != nil {
		if fit := serverFit(env.Size, spec.Software.Memory(), s.cfg.Server()); !fit.OK {
			return SandboxSpec{}, fmt.Errorf("%w: %q: %s", ErrEnvironmentUnfit, env.Slug, fit.Reason)
		}
	}
	if s.cfg.TeamServices != nil {
		spec.ServiceAuths = s.cfg.TeamServices.PullAuths(ctx, tenantID, spec.Software)
	}
	return spec, nil
}

// sandboxBytes is the memory of the sandbox the run asks for first, its services included.
func (s *RunService) sandboxBytes(ctx context.Context, run Run, at AgentType) (int64, error) {
	envs, err := s.agentEnvironments(ctx, at)
	if err != nil {
		return 0, err
	}
	env, err := pickEnvironment(envs, "", recordedEnvironment(run))
	if err != nil {
		return 0, err
	}
	bytes, err := quantity.Parse(env.Size.Memory)
	if err != nil {
		return 0, fmt.Errorf("%w: size.memory %q: %w", errSandboxSize, env.Size.Memory, err)
	}
	catalog, err := s.cfg.tenantCatalog(ctx, run.TenantID)
	if err != nil {
		return 0, err
	}
	resolved, err := catalog.Resolve(env.Software)
	if err != nil {
		return 0, fmt.Errorf("resolve the software of %q: %w", env.Slug, err)
	}
	return bytes + resolved.Memory(), nil
}

// environmentAccessKey is what an environment adds to what its sandbox may reach.
type environmentAccessKey struct {
	Hosts      []string
	Connectors []Connector
}

// recordSandboxEnvironment stores the run's environment and emits the event
// naming the environment and image a sandbox started in.
func (s *RunService) recordSandboxEnvironment(ctx context.Context, runID, action string, spec SandboxSpec) {
	if err := s.envs.SetRunEnvironment(ctx, runID, environmentIDPtr(spec.EnvironmentID)); err != nil {
		s.logger.Warn(ctx, "recording the run's environment failed",
			logging.Field{Key: "run_id", Value: runID},
			logging.Field{Key: "error", Value: err.Error()},
		)
	}
	payload, _ := json.Marshal(map[string]string{
		"action":      action,
		"environment": spec.Environment,
		"image":       spec.Image,
	})
	at := eventTime()
	defer s.pubsub.LockRun(runID)()
	seqNo, err := s.repo.AppendRunEvent(ctx, RunEvent{RunID: runID, EventType: eventSandboxEnvironment, Payload: payload, CreatedAt: at})
	if err != nil {
		s.logger.Warn(ctx, "persisting the sandbox_environment event failed",
			logging.Field{Key: "run_id", Value: runID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		seqNo = 0
	}
	s.pubsub.Publish(runID, PushedEvent{Type: eventSandboxEnvironment, Payload: payload, SequenceNo: seqNo, At: at})
}

// ListRunEnvironments lists the environments the run's agent may use.
func (s *RunService) ListRunEnvironments(ctx context.Context, runID string) ([]RunEnvironment, error) {
	run, at, err := s.runAndAgent(ctx, runID)
	if err != nil {
		return nil, err
	}
	envs, err := s.agentEnvironments(ctx, *at)
	if err != nil {
		return nil, err
	}
	current, live, err := s.currentEnvironment(ctx, *run)
	if err != nil {
		return nil, err
	}
	catalog, err := s.cfg.tenantCatalog(ctx, at.TenantID)
	if err != nil {
		return nil, err
	}
	out := make([]RunEnvironment, 0, len(envs))
	for i, e := range envs {
		out = append(out, RunEnvironment{
			Slug:        e.Slug,
			Name:        e.Name,
			Description: e.Description,
			Image:       e.SandboxImage,
			Size:        e.Size,
			Default:     i == 0,
			Current:     live && e.ID == current,
			Software:    softwareSummary(catalog, e.Software),
		})
	}
	return out, nil
}

// runAndAgent loads a run and its agent type.
func (s *RunService) runAndAgent(ctx context.Context, runID string) (*Run, *AgentType, error) {
	run, err := s.repo.GetRun(ctx, runID)
	if err != nil {
		return nil, nil, err
	}
	at, err := s.atRepo.GetAgentType(ctx, run.AgentTypeID)
	if err != nil {
		return nil, nil, fmt.Errorf("get agent type: %w", err)
	}
	return run, at, nil
}

// environmentIDPtr stores the built-in default as NULL.
func environmentIDPtr(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}
