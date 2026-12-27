package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/grading"
	inference "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// Asking a model questions about a run, apart from the grade jobs.

const (
	// modelKindTTL is how long the asker keeps what the catalog says about a model.
	modelKindTTL = 5 * time.Minute
	// modelKindTimeout bounds reading it.
	modelKindTimeout = 10 * time.Second
)

// askClient is the inference gateway as the asker uses it. *inference.Client implements it.
type askClient interface {
	SystemOne(ctx context.Context, bearer string, req inference.SystemOneRequest) (inference.SystemOneResponse, error)
	ChatCompletion(ctx context.Context, bearer string, req inference.ChatRequest) (inference.ChatResponse, error)
	ModelsByCapability(ctx context.Context, bearer, capability string) ([]inference.DecisionModel, error)
	ModelFacts(ctx context.Context, bearer, id string) (inference.ModelFacts, error)
}

// AskRequest is questions about one run for one model.
type AskRequest struct {
	// Model is family/name: a decision model or a chat model.
	Model string
	// AppliesWhen is a yes or no question asked beside the others. Empty asks none.
	AppliesWhen string
	Questions   []v1alpha1.GraderQuestion
	// State is the JSON of a grading.Snapshot. Ask fits it to the model's window.
	State []byte
	// Bearer gives the token the call is made with. It is read only when a call is made.
	Bearer func(ctx context.Context) (string, error)
}

// AskReply is what a model answered. Answers is keyed by question name, and by appliesKey for
// AppliesWhen. An answer of a chat model has the probabilities grading.Stated gives it.
type AskReply struct {
	Answers map[string]inference.Answer
	// StateCap is the tool_result cap in characters the state was fitted with, nil when it was not capped.
	StateCap *int
	// TooLarge is set when the state does not fit the window at any cap. The model was then not asked.
	TooLarge     bool
	ModelServed  string
	UsageID      string
	InputTokens  int64
	OutputTokens int64
	// CostUSD is nil when the model has no price.
	CostUSD *float64
}

// ModelAsker asks a decision model or a chat model questions about a run.
type ModelAsker struct {
	client         askClient
	selfToken      ServiceTokenSource
	decisionWindow int
	now            func() time.Time

	mu    sync.Mutex
	kinds map[string]modelKind
}

// modelKind is how a model is asked. facts are of a chat model.
type modelKind struct {
	chat  bool
	facts inference.ModelFacts
	until time.Time
}

// NewModelAsker returns the asker. selfToken is keelgate-agents' own token, which reads the catalog. decisionWindow is
// the input window of a decision model in tokens, and zero takes the default.
func NewModelAsker(client *inference.Client, selfToken ServiceTokenSource, decisionWindow int) *ModelAsker {
	return newModelAsker(client, selfToken, decisionWindow)
}

func newModelAsker(client askClient, selfToken ServiceTokenSource, decisionWindow int) *ModelAsker {
	if decisionWindow <= 0 {
		decisionWindow = grading.DefaultWindow
	}
	return &ModelAsker{client: client, selfToken: selfToken, decisionWindow: decisionWindow, now: time.Now, kinds: map[string]modelKind{}}
}

// Ask puts the questions to the model once and returns one answer for each. An answer that is
// malformed, partial, cut or late is errChatAnswer. The reply of an error has only its StateCap, and what the answer cost
// when there was one.
func (a *ModelAsker) Ask(ctx context.Context, req AskRequest) (AskReply, error) {
	kind, err := a.kindOf(ctx, req.Model)
	if err != nil {
		return AskReply{}, err
	}
	if kind.chat {
		return a.askChat(ctx, req, kind.facts)
	}
	return a.askDecision(ctx, req)
}

// kindOf reads the kind of a model from the catalog. A model in neither list is asked as a
// decision model, whose call then says what is wrong with it.
func (a *ModelAsker) kindOf(ctx context.Context, model string) (modelKind, error) {
	a.mu.Lock()
	kind, ok := a.kinds[model]
	a.mu.Unlock()
	if ok && a.now().Before(kind.until) {
		return kind, nil
	}
	ctx, cancel := context.WithTimeout(ctx, modelKindTimeout)
	defer cancel()
	bearer, err := a.selfToken(ctx)
	if err != nil {
		return modelKind{}, fmt.Errorf("service token: %w", err)
	}
	decisions, err := a.client.ModelsByCapability(ctx, bearer, inference.CapabilityDecision)
	if err != nil {
		return modelKind{}, fmt.Errorf("read the kind of the model: %w", err)
	}
	kind = modelKind{until: a.now().Add(modelKindTTL)}
	if !slices.ContainsFunc(decisions, func(m inference.DecisionModel) bool { return m.ID == model }) {
		kind.facts, err = a.client.ModelFacts(ctx, bearer, model)
		if errors.Is(err, inference.ErrModelNotFound) {
			return modelKind{}, nil
		}
		if err != nil {
			return modelKind{}, fmt.Errorf("read the kind of the model: %w", err)
		}
		kind.chat = true
	}
	a.mu.Lock()
	a.kinds[model] = kind
	a.mu.Unlock()
	return kind, nil
}

// askDecision asks System One.
func (a *ModelAsker) askDecision(ctx context.Context, req AskRequest) (AskReply, error) {
	call := inference.SystemOneRequest{Model: req.Model, Questions: decisionQuestions(req.AppliesWhen, req.Questions), DecisionTimeout: gradeDecisionTimeout}
	overhead, err := json.Marshal(call)
	if err != nil {
		return AskReply{}, fmt.Errorf("encode grading request: %w", err)
	}
	// The window is net of the questions, which the call sends beside the state.
	state, reply, err := fitState(req.State, a.decisionWindow-grading.EstimateTokens(overhead))
	if err != nil || reply.TooLarge {
		return reply, err
	}
	call.State = state
	bearer, err := req.Bearer(ctx)
	if err != nil {
		return reply, err
	}
	resp, err := a.client.SystemOne(ctx, bearer, call)
	if err != nil {
		return reply, err
	}
	reply.Answers = resp.Answers
	reply.ModelServed, reply.UsageID, reply.CostUSD = resp.Model, resp.UsageID, resp.CostUSD
	reply.InputTokens, reply.OutputTokens = resp.Usage.InputTokens, resp.Usage.OutputTokens
	return reply, nil
}

// fitState fits a snapshot to window tokens and starts the reply that says how.
func fitState(snapshot []byte, window int) (json.RawMessage, AskReply, error) {
	state, err := grading.Fit(snapshot, window)
	if err != nil {
		return nil, AskReply{}, err
	}
	reply := AskReply{TooLarge: state.TooLarge}
	if state.Cap != grading.Uncapped {
		reply.StateCap = new(int(state.Cap))
	}
	return json.RawMessage(state.JSON), reply, nil
}
