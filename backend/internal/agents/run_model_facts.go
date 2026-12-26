package agents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// modelFactsReader asks the inference gateway what its catalog says about a model.
type modelFactsReader interface {
	ModelFacts(ctx context.Context, bearer, model string) (inference.ModelFacts, error)
}

// modelFactsTimeout bounds the lookup: a run that could work must not wait for it.
const modelFactsTimeout = 3 * time.Second

// errSpanModelFacts is the static span status of a failed lookup.
var errSpanModelFacts = errors.New("look up model facts")

// SetModelFactsReader installs the gateway lookup of what a run's model takes,
// called with keelgate-agents' own token. When unset, every model starts with a
// harness's cautious defaults.
func (s *RunService) SetModelFactsReader(r modelFactsReader, selfToken ServiceTokenSource) {
	s.modelFacts, s.selfToken = r, selfToken
}

// factsOfModel is what the catalog says about the model of at, for a harness that
// has to be told. It is nil for the others, and when the gateway does not
// answer: the run then starts with cautious defaults, which work with any model.
func (s *RunService) factsOfModel(ctx context.Context, at AgentType, runID string) *sessionmanager.ModelFacts {
	if s.modelFacts == nil || at.Framework != AgentFrameworkEvo || at.model() == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, modelFactsTimeout)
	defer cancel()
	ctx, span := agentsTracer.Start(ctx, "agents.factsOfModel")
	defer span.End()
	facts, err := s.lookUpModel(ctx, at.model())
	if err != nil {
		observability.RecordFailure(span, err, errSpanModelFacts)
		s.logger.Warn(ctx, "run starts without the facts of its model",
			logging.Field{Key: "run_id", Value: runID},
			logging.Field{Key: "model", Value: at.model()},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return nil
	}
	return &sessionmanager.ModelFacts{
		ContextWindow: facts.ContextWindow, MaxOutputTokens: facts.MaxOutputTokens,
		InputModalities: facts.InputModalities, Dialects: facts.Dialects, ReasoningEfforts: facts.ReasoningEfforts,
		WantsReasoning: facts.WantsReasoning,
	}
}

func (s *RunService) lookUpModel(ctx context.Context, model string) (inference.ModelFacts, error) {
	bearer, err := s.selfToken(ctx)
	if err != nil {
		return inference.ModelFacts{}, fmt.Errorf("service token: %w", err)
	}
	return s.modelFacts.ModelFacts(ctx, bearer, model)
}
