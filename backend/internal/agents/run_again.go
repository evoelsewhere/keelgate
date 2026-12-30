package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
)

// Running a failed run again: a new run with the same first message, of the person who asks.

var (
	// ErrRunAgainRefused is returned when anyone but a person asks to run a run again.
	ErrRunAgainRefused = errors.New("only a person can run a failed run again")
	// ErrRunAgainStarterOnly is returned when somebody else asks to run a delegated run again. The new run would act
	// with their access on a message they did not write.
	ErrRunAgainStarterOnly = errors.New("this agent acts with the access of the person who runs it: only the person who started this run can run it again")
	// ErrRunNotFailed is returned for a run that did not fail.
	ErrRunNotFailed = errors.New("only a failed run can be run again")
	// ErrNoFirstMessage is returned for a run whose first message is not recorded in full.
	ErrNoFirstMessage = errors.New("the first message of this run is not recorded")
	// ErrRunAgainAgentGone is returned when the run's agent cannot be started any more.
	ErrRunAgainAgentGone = errors.New("the agent of this run no longer exists")
	// ErrRunAgainOpen is returned when somebody else runs the run again right now and the caller may not read theirs.
	ErrRunAgainOpen = errors.New("somebody is running this run again right now")
	// ErrRerunRefused is returned to a trigger whose lost run is not one to run again.
	ErrRerunRefused = errors.New("this run is not started again")
)

// secondAttempt is the number of the run that runs a delivery's lost run again. There is no third.
const secondAttempt = 2

// startCutShortAfter is how old a run that was never queued must be before its start counts as cut short. A start that
// is on its way takes seconds.
const startCutShortAfter = time.Minute

// firstMessage is what a run was started with. Tagged says that the agent was given a block about Mentions.
type firstMessage struct {
	Content  string
	Mentions []Mention
	Tagged   bool
	Event    *RunEventSummary
	// RecordDeleted says that the run's events were deleted, and Mentions and Event with them.
	RecordDeleted bool
}

// RunAgain starts a new run of a failed run's agent with the same first message. It belongs to the caller: nothing of
// the trigger, sender, event chain or delegation of the first run goes with it, and what the message tags is looked up
// with the caller's rights. While such a run is open, it is returned with AlreadyStarted set and nothing starts.
func (s *RunService) RunAgain(ctx context.Context, runID string) (*Run, error) {
	if !isPerson(ctx) {
		return nil, ErrRunAgainRefused
	}
	run, at, err := s.loadRunForAction(ctx, runID, "read")
	if err != nil {
		return nil, err
	}
	if at.IsDelegated() && !isRunStarter(ctx, run) {
		return nil, ErrRunAgainStarterOnly
	}
	if run.State != RunStateFailed {
		return nil, fmt.Errorf("%w (state: %s)", ErrRunNotFailed, run.State)
	}
	req, err := s.rerunRequest(ctx, *run)
	if err != nil {
		return nil, err
	}
	again, err := s.StartRun(ctx, req)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrRunAgainAgentGone
	}
	if err != nil || !again.AlreadyStarted {
		return again, err
	}
	// Another person may have started it, whose runs the caller may not read.
	if _, _, err = s.loadRunForAction(ctx, again.ID, "read"); errors.Is(err, ErrNotFound) {
		return nil, ErrRunAgainOpen
	}
	return again, err
}

// rerunRequest is what of a failed run goes with the run that runs it again: the agent, the first message with what it
// tags, and the model or effort its starter chose.
func (s *RunService) rerunRequest(ctx context.Context, run Run) (StartRunRequest, error) {
	first, err := s.repo.FirstMessage(ctx, run.ID)
	if err != nil {
		return StartRunRequest{}, err
	}
	// Tags without a record of what they name would leave the agent with bare names.
	if first.RecordDeleted && first.Tagged {
		return StartRunRequest{}, fmt.Errorf("%w, and with them what its first message tags: start a new run", ErrRunRecordDeleted)
	}
	if first.Content == "" || first.Tagged && len(first.Mentions) == 0 {
		return StartRunRequest{}, ErrNoFirstMessage
	}
	req := StartRunRequest{AgentTypeID: run.AgentTypeID, InitialMessage: first.Content, Mentions: first.Mentions, rerunOf: run.ID}
	if run.ModelChosen {
		req.ReasoningEffort = run.ReasoningEffort
	}
	if run.modelChoice == choiceModel {
		req.ModelID = run.ModelID
	}
	return req, nil
}

// triggerRerun fills a trigger's start of its lost run's second attempt from the first run. A request that names no run
// comes back as it is. A run that got another message since is not run again: its first message alone would repeat
// work that is done.
func (s *RunService) triggerRerun(ctx context.Context, req StartRunRequest) (StartRunRequest, error) {
	if req.RerunOf == "" {
		return req, nil
	}
	if claims := claimsFromContext(ctx); claims == nil || !isTriggerPrincipal(claims) {
		return req, ErrRunAgainRefused
	}
	first, err := s.repo.GetRun(ctx, req.RerunOf)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return req, err
	}
	if err != nil || !first.startedFor(req) {
		return req, fmt.Errorf("%w: it does not exist", ErrRerunRefused)
	}
	if first.State != RunStateFailed || first.RerunOf != "" {
		return req, fmt.Errorf("%w: only the first run of a delivery is, once it failed", ErrRerunRefused)
	}
	later, err := s.repo.HasLaterMessage(ctx, first.ID)
	if err != nil {
		return req, err
	}
	if later {
		return req, fmt.Errorf("%w: it got another message before it was lost", ErrRerunRefused)
	}
	message, check, err := s.firstStart(ctx, first.ID)
	if err != nil {
		return req, err
	}
	if message.RecordDeleted {
		// Whether it got another message is not known any more.
		return req, fmt.Errorf("%w: %w", ErrRerunRefused, ErrRunRecordDeleted)
	}
	return StartRunRequest{
		CheckFirst: check, TenantID: req.TenantID, AgentTypeID: req.AgentTypeID, InitialMessage: message.Content, Event: message.Event,
		TriggerID: req.TriggerID, TriggerName: req.TriggerName, TriggerKind: req.TriggerKind, DeliveryID: req.DeliveryID,
		TriggerIdleTimeoutSecs: req.TriggerIdleTimeoutSecs, Sender: first.StartedBy.Sender,
		CausedBy: first.CausedBy, ChainDepth: first.ChainDepth, rerunOf: first.ID, attempt: secondAttempt,
	}, nil
}

// startedFor reports whether the run was started for the trigger, delivery and agent that req names.
func (r *Run) startedFor(req StartRunRequest) bool {
	by := r.StartedBy
	return r.TenantID == req.TenantID && r.AgentTypeID == req.AgentTypeID && by != nil &&
		by.TriggerID == req.TriggerID && by.DeliveryID != "" && by.DeliveryID == req.DeliveryID
}

// openRerun is the open run that runs run's first run again. gone reports that it is open no more, so the caller may
// create one, or that its start was cut short before it was queued, which ends it.
func (s *RunService) openRerun(ctx context.Context, run Run) (open *Run, gone bool, err error) {
	open, err = s.repo.OpenRerun(ctx, run.TenantID, run.RerunOf)
	if errors.Is(err, ErrNotFound) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get the open run: %w", err)
	}
	open.AlreadyStarted = true
	if time.Since(open.CreatedAt) < startCutShortAfter {
		return open, false, nil
	}
	gone, err = s.discardCutShort(ctx, open.ID)
	return open, gone, err
}

func (c *Controller) handleRunAgain(w http.ResponseWriter, r *http.Request) {
	// A delegated agent's run start forwards the caller's bearer, as handleStartRun does.
	ctx := withCallerBearerFrom(r.Context(), r)
	run, err := c.runs.RunAgain(ctx, r.PathValue("id"))
	if err != nil {
		if !c.writeMentionError(ctx, w, err) {
			apiErr, logged := runAgainError(err)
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

func runAgainError(err error) (apiErr *api.APIError, logged error) {
	switch {
	case errors.Is(err, ErrNotFound):
		return api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil), nil
	case errors.Is(err, ErrRunAgainRefused), errors.Is(err, ErrRunAgainStarterOnly):
		return api.ForbiddenError(api.ErrCodeForbidden, err.Error(), nil), nil
	case errors.Is(err, ErrRunNotFailed), errors.Is(err, ErrNoFirstMessage), errors.Is(err, ErrRunRecordDeleted), errors.Is(err, ErrRunAgainAgentGone), errors.Is(err, ErrRunAgainOpen):
		return api.ConflictError(api.ErrCodeConflict, err.Error(), nil), nil
	}
	return startRunError(err)
}

// openRunPredicate is the condition of the unique index runs_open_rerun_key, which admits one open run for each run
// that is run again.
const openRunPredicate = `rerun_of IS NOT NULL AND state NOT IN ('completed', 'failed', 'budget_exhausted', 'terminated')`

// OpenRerun returns the open run that runs the run again, or ErrNotFound.
func (r *PostgresRepository) OpenRerun(ctx context.Context, tenantID, runID string) (*Run, error) {
	return scanRun(r.pool.QueryRow(ctx, selectRun+` WHERE r.tenant_id = $1 AND r.rerun_of = $2
		AND r.state NOT IN ('completed', 'failed', 'budget_exhausted', 'terminated')`, tenantID, runID))
}

// FirstMessage returns what the run was started with. The mentions and the event are those the run's page shows.
func (r *PostgresRepository) FirstMessage(ctx context.Context, runID string) (firstMessage, error) {
	var m firstMessage
	var recorded []byte
	err := r.pool.QueryRow(ctx, `
		SELECT r.initial_message, r.initial_tagged <> '', r.record_deleted_at IS NOT NULL, (
		    SELECT e.payload FROM run_events e
		    WHERE e.run_id = r.id AND e.event_type = $2 AND e.payload->>'content' = r.initial_message
		    ORDER BY e.sequence_no LIMIT 1)
		FROM runs r WHERE r.id = $1`, runID, eventHumanMessage).Scan(&m.Content, &m.Tagged, &m.RecordDeleted, &recorded)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, ErrNotFound
	}
	if err != nil {
		return m, fmt.Errorf("read the run's first message: %w", err)
	}
	if len(recorded) > 0 {
		var p humanMessagePayload
		if err := json.Unmarshal(recorded, &p); err != nil {
			return m, fmt.Errorf("decode the run's first message: %w", err)
		}
		m.Mentions, m.Event = p.Mentions, p.Event
	}
	return m, nil
}

// HasLaterMessage reports whether the run was sent a message after its first.
func (r *PostgresRepository) HasLaterMessage(ctx context.Context, runID string) (bool, error) {
	var later bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM run_messages WHERE run_id = $1)`, runID).Scan(&later); err != nil {
		return false, fmt.Errorf("look for later messages of the run: %w", err)
	}
	return later, nil
}
