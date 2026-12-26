package agents

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/grading"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// The questions of a case, asked of a model as a Grader's are. The answers stay with the result and count in no grade.

// CaseAsker asks the questions of cases. It implements caseAsker.
type CaseAsker struct {
	events interface {
		ListRunEvents(ctx context.Context, runID string, afterSeqNo int64) ([]RunEvent, error)
	}
	tokens graderTokens
	asker  *ModelAsker
}

// NewCaseAsker builds the asker. It works as the tenant's grading principal, whose grant holds the model of each open
// comparison.
func NewCaseAsker(repo *PostgresRepository, tokens *GraderPrincipal, asker *ModelAsker) *CaseAsker {
	return &CaseAsker{events: repo, tokens: tokens, asker: asker}
}

// AskAbout asks the questions about a run and scores each answer with the default thresholds. It
// also returns what the model cost, also with an error.
func (a *CaseAsker) AskAbout(ctx context.Context, tenantID, model, runID string, questions []CaseQuestion) ([]CaseAnswer, float64, error) {
	recorded, err := a.events.ListRunEvents(ctx, runID, 0)
	if err != nil {
		return nil, 0, fmt.Errorf("read the run: %w", err)
	}
	state := make([]grading.Event, len(recorded))
	for i, e := range recorded {
		state[i] = grading.Event{Seq: e.SequenceNo, Type: e.EventType, Payload: e.Payload}
	}
	snapshot, err := grading.BuildSnapshot(state)
	if err != nil {
		return nil, 0, err
	}
	version := graderVersion{Threshold: defaultThreshold}
	for i, q := range questions {
		version.Questions = append(version.Questions, v1alpha1.GraderQuestion{Name: "q" + strconv.Itoa(i+1), Type: string(grading.Boolean), Question: q.Question, Expect: &q.Expect})
	}
	reply, err := a.asker.Ask(ctx, AskRequest{Model: model, Questions: version.Questions, State: snapshot.JSON,
		Bearer: func(ctx context.Context) (string, error) { return a.tokens.Token(ctx, tenantID) }})
	if err != nil {
		return nil, 0, err
	}
	cost := 0.0
	if reply.CostUSD != nil {
		cost = *reply.CostUSD
	}
	if reply.TooLarge {
		return nil, cost, errors.New("the run is too long for the model")
	}
	_, answers, err := version.scoreInput(reply.Answers)
	if err != nil {
		return nil, cost, err
	}
	grade, err := grading.Score(version.gradingSpec(), nil, answers)
	if err != nil {
		return nil, cost, err
	}
	out := make([]CaseAnswer, len(questions))
	for i, q := range grade.Questions {
		out[i] = CaseAnswer{Question: questions[i].Question, Verdict: string(q.Verdict), Reason: reply.Answers[q.Question].Reason}
	}
	return out, cost, nil
}
