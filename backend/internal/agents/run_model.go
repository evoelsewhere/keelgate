package agents

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// The model and effort of one run (docs/adr/2026-12-23-chat-composer.md, Decision 4).

// RunModelChoice says whether people may choose the model and effort of an agent's runs.
type RunModelChoice string

const (
	// RunModelAllowed lets the starter of a run choose. It is the default.
	RunModelAllowed RunModelChoice = "allowed"
	// RunModelFixed keeps every run on the agent's own model and effort.
	RunModelFixed RunModelChoice = "fixed"
)

// OrDefault is c, or RunModelAllowed when c is empty.
func (c RunModelChoice) OrDefault() RunModelChoice {
	if c == "" {
		return RunModelAllowed
	}
	return c
}

// runChoice is what the starter of a run chose, stored in runs.model_choice.
type runChoice string

const (
	// choiceModel is a chosen model. The run's effort goes with it, empty for the model's default.
	choiceModel runChoice = "model"
	// choiceEffort is a chosen effort on the agent's model.
	choiceEffort runChoice = "effort"
)

var (
	// ErrInvalidRunModelChoice rejects a run_model_choice other than allowed and fixed.
	ErrInvalidRunModelChoice = errors.New("invalid run_model_choice")
	// ErrRunChoiceRefused is a model or effort sent by a caller that is not a person.
	ErrRunChoiceRefused = errors.New("only a person can choose the model or effort of a run")
	// ErrRunModelFixed is a model or effort sent for an agent that runs on its own settings only.
	ErrRunModelFixed = errors.New("this agent does not take another model or effort for a run")
	// ErrRunModelInvalid is a chosen model id that does not name one model.
	ErrRunModelInvalid = errors.New("invalid model_id: it must be family/name")
	// ErrRunModelNotHeld is a chosen model the caller may not use. It matches ErrForbidden.
	ErrRunModelNotHeld = fmt.Errorf("%w: you do not hold the scope of the chosen model", ErrForbidden)
	// ErrRunModelGrant means the agent's grant did not take the chosen model, so the run did not start.
	ErrRunModelGrant = errors.New("the agent's access to the chosen model could not be written")
)

// runModelRequest is the chosen part of a start request. The zero value chooses nothing.
type runModelRequest struct {
	choice runChoice
	model  string
	effort effort.Level
}

// authorizeRunModel decides what a start request chooses for its run. A model equal to the agent's own is no choice.
func (s *RunService) authorizeRunModel(ctx context.Context, req StartRunRequest, at AgentType, startedBy *StartedByTrigger) (runModelRequest, error) {
	model, level := req.ModelID, req.ReasoningEffort
	if model == at.model() {
		model = ""
	}
	if model == "" && level == "" {
		return runModelRequest{}, nil
	}
	if !isPerson(ctx) || startedBy != nil {
		return runModelRequest{}, ErrRunChoiceRefused
	}
	if err := validateReasoningEffort(level); err != nil {
		return runModelRequest{}, err
	}
	if at.RunModelChoice.OrDefault() == RunModelFixed {
		return runModelRequest{}, fmt.Errorf("%w: its run_model_choice is fixed", ErrRunModelFixed)
	}
	if handSetInferenceScopes(at) {
		return runModelRequest{}, fmt.Errorf("%w: its inference scopes were set by hand", ErrRunModelFixed)
	}
	if model == "" {
		return runModelRequest{choice: choiceEffort, effort: level}, nil
	}
	if err := s.authz.checkRunModel(ctx, model); err != nil {
		return runModelRequest{}, err
	}
	return runModelRequest{choice: choiceModel, model: model, effort: level}, nil
}

// isPerson reports whether the caller is a person acting for themselves, signed in or with a token of theirs.
func isPerson(ctx context.Context) bool {
	claims := claimsFromContext(ctx)
	if claims == nil || policy.DelegationFromContext(ctx) != nil {
		return false
	}
	pt := claims.Keelgate.PrincipalType
	return pt == token.PrincipalTypeHuman || pt == token.PrincipalTypePAT
}

// handSetInferenceScopes reports whether a person named the agent's inference scopes. The grant then holds exactly
// those, so no run can add a model to it.
func handSetInferenceScopes(at AgentType) bool {
	return !scopeSetsEqual(inferenceScopes(at.GrantScopes), deriveInferenceScopes(at.model()))
}

// checkRunModel refuses a model the principal may not use: each scope the agent gets for it must be the principal's.
func (a *Authz) checkRunModel(ctx context.Context, model string) error {
	family, name, _ := strings.Cut(model, "/")
	// A "*" reads as a pattern to people and names no model.
	if len(deriveInferenceScopes(model)) != 2 || strings.Contains(model, "*") {
		return ErrRunModelInvalid
	}
	for _, check := range []struct {
		path   []string
		action string
	}{{nil, "invoke"}, {[]string{family, name}, "use"}} {
		r, err := a.eval.Check(ctx, policy.CheckInput{
			Claims:       claimsFromContext(ctx),
			Delegation:   policy.DelegationFromContext(ctx),
			ResourceType: "inference",
			PathSegments: check.path,
			Action:       check.action,
		})
		if err != nil {
			return fmt.Errorf("authz check run model: %w", err)
		}
		if !r.Allow {
			return fmt.Errorf("%w: requires %s", ErrRunModelNotHeld, policy.DeriveRequiredScope("inference", check.path, check.action))
		}
	}
	return nil
}

// runAgent is the agent as run runs it: what its starter chose in place of the agent's own. The copy is for the
// run's session and records only, and is never saved.
func runAgent(at AgentType, run Run) AgentType {
	switch run.modelChoice {
	case choiceModel:
		model := run.ModelID
		at.ModelID, at.ReasoningEffort = &model, run.ReasoningEffort
	case choiceEffort:
		at.ReasoningEffort = run.ReasoningEffort
	}
	return at
}

// grantRunModel writes the agent's grant with the model the new run chose. The run is stored, so the grant holds it
// among the models of the agent's open runs.
func (s *RunService) grantRunModel(ctx context.Context, run *Run) error {
	if run.modelChoice != choiceModel {
		return nil
	}
	if err := withLiveAgent(ctx, s.atRepo, run.AgentTypeID, s.runtime.EnsureAgentGrant); err != nil {
		return fmt.Errorf("%w: %w", ErrRunModelGrant, err)
	}
	return nil
}

// releaseRunModel writes the grant again when a run with a chosen model has ended, which takes the model out
// unless another open run uses it. A failure is logged: the grant sync writes the grant again within a minute.
func (s *RunService) releaseRunModel(ctx context.Context, run *Run) {
	if run == nil || run.modelChoice != choiceModel {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if err := withLiveAgent(ctx, s.atRepo, run.AgentTypeID, s.runtime.EnsureAgentGrant); err != nil {
		s.logger.Warn(ctx, "taking the model of an ended run out of the agent's grant failed",
			logging.Field{Key: "run_id", Value: run.ID},
			logging.Field{Key: "error", Value: err.Error()},
		)
	}
}
