package triggers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	inferenceclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// joinableRunStates are the run states a delivery may join (ADR Decision 12).
var joinableRunStates = []string{"active", "idle"}

var (
	// errNoRouting marks a routed trigger stored without its routing object.
	errNoRouting = errors.New("routed trigger has no routing configuration")
	// errNoDecisionClient marks a service built without the inference client.
	errNoDecisionClient = errors.New("no decision model client configured")
	// errNoCandidateAgents is returned when none of the candidates can be read.
	errNoCandidateAgents = errors.New("none of the candidate agents could be read")
	// errNotCandidate marks a chosen agent that left the trigger's list before its run started.
	errNotCandidate = errors.New("the chosen agent is no longer one of the trigger's candidates")
	// errNoDecisionRecord marks a decision that was refused as a duplicate and cannot be read.
	errNoDecisionRecord = errors.New("the routing decision of this delivery is missing")
)

// Holding a fire whose join key names a starting run (ADR Decision 7).
const (
	startingRunHolds     = 6
	startingRunHoldDelay = 10 * time.Second
)

// routedTimeout bounds one routed dispatch, asking the router included. It must
// end well inside StaleClaimWindow, as the claim is stamped before it starts.
func routedTimeout(t Trigger) time.Duration { return t.dispatchTimeout() + routerTimeout }

// holdForStartingRun is returned by route when the fire should wait for runID to start.
type holdForStartingRun struct{ runID string }

func (h *holdForStartingRun) Error() string { return "run " + h.runID + " is starting" }

// dispatchRouted routes one fire of a routed trigger and records the outcomes
// (ADR Decision 2). ctx records. held reports a fire returned to the queue to
// wait for a starting run or for a platform fault to pass. An error is one that
// could not be returned.
func (s *Service) dispatchRouted(ctx context.Context, t Trigger, p PendingDelivery) (held bool, err error) {
	d, errs, err := s.route(ctx, t, p)
	if again, ok := errors.AsType[*startAgainError](err); ok {
		if mayWait(t, p, again.err) {
			if d != nil {
				// The agents that started, or failed for good, have their outcome already.
				s.recordRouted(ctx, t, p.DeliveryID, d, errs)
			}
			return true, s.waitToStart(ctx, t, p, again.err)
		}
		err = again.err
	}
	var hold *holdForStartingRun
	if errors.As(err, &hold) {
		reason := fmt.Sprintf(waitingReasonPrefix+"for run %s to start before joining it (hold %d of %d)", hold.runID, p.HoldCount+1, startingRunHolds)
		holdErr := s.repo.HoldPending(ctx, p.ID, p.DeliveryID, startingRunHoldDelay, reason)
		if holdErr == nil {
			return true, nil
		}
		s.logger.Error(ctx, "failed to hold a fire for a starting run",
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "delivery_id", Value: p.DeliveryID},
			logging.Field{Key: "error", Value: holdErr.Error()},
		)
		err = fmt.Errorf("hold for starting run: %w", holdErr)
		if mayWait(t, p, holdErr) {
			return true, err
		}
	}
	if p.HoldCount > 0 {
		s.clearHoldReason(ctx, t, p.DeliveryID)
	}
	if err != nil {
		s.recordDispatchFailure(ctx, t, p.DeliveryID, err)
		return false, nil
	}
	s.recordRouted(ctx, t, p.DeliveryID, d, errs)
	return false, nil
}

// recordRouted records what came of each chosen agent. Failures go first, so
// that a delivery with a started run reads as dispatched and counts no failure.
// A resumed dispatch records nothing twice.
func (s *Service) recordRouted(ctx context.Context, t Trigger, deliveryID string, d *RoutingDecision, errs map[string]error) {
	recorded := s.recordedOutcomes(ctx, t, deliveryID)
	if startsNone(d.Outcome) {
		if slices.ContainsFunc(recorded, func(r DeliveryRun) bool { return r.Status == RunStatusUnrouted }) {
			s.outcomes.derive(ctx, deliveryID)
			return
		}
		s.recordUnrouted(ctx, t, deliveryID, d)
		return
	}
	s.recordFailedPicks(ctx, t, deliveryID, d, errs, recorded)
	for _, pick := range d.Candidates {
		status := RunStatusDispatched
		if pick.Status == PickJoined {
			status = RunStatusJoined
		} else if pick.Status != PickStarted {
			continue
		}
		run := t
		if t.Routing != nil {
			run.AgentSlug = t.Routing.candidateSlugs[pick.AgentTypeID]
		}
		s.recordStarted(ctx, run, deliveryID, status, deref(pick.RunID))
	}
}

// recordFailedPicks records each chosen agent that failed and is not in
// recorded. The delivery is one failure toward auto-pause, however many of its
// agents failed, and none when another one started.
func (s *Service) recordFailedPicks(ctx context.Context, t Trigger, deliveryID string, d *RoutingDecision, errs map[string]error, recorded []DeliveryRun) {
	var counted error
	for _, pick := range d.Candidates {
		if pick.Status != PickFailed && pick.Status != PickOverLimit {
			continue
		}
		err := errs[pick.AgentTypeID]
		if err == nil {
			// A dispatcher that died left the pick behind, with its reason as text.
			err = errors.New(deref(pick.Error))
			if pick.Status == PickOverLimit {
				err = &heldPick{deref(pick.Error)}
			}
		}
		if slices.ContainsFunc(recorded, func(r DeliveryRun) bool { return r.RunID == nil && deref(r.Error) == deref(pick.Error) }) {
			continue
		}
		s.recordFailedDispatch(ctx, t, deliveryID, err)
		if counted == nil && countsTowardAutoPause(err) {
			counted = err
		}
	}
	started := slices.ContainsFunc(d.Candidates, func(p RoutePick) bool { return p.RunID != nil && p.Status != PickFailed && p.Status != PickOverLimit })
	if !started && counted != nil {
		s.noteFailure(ctx, t, counted)
	}
}

// heldPick is the limit that held a recorded pick back, in the words that were stored.
type heldPick struct{ reason string }

func (e *heldPick) Error() string { return e.reason }

func (e *heldPick) Unwrap() error {
	if strings.Contains(e.reason, agentsclient.ErrFactoryLimit.Error()) {
		return agentsclient.ErrFactoryLimit
	}
	return agentsclient.ErrTicketLimit
}

// clearHoldReason removes the hold reason from a delivery that has left the
// hold, so it no longer reads as waiting once it routes.
func (s *Service) clearHoldReason(ctx context.Context, t Trigger, deliveryID string) {
	if err := s.repo.ClearDeliveryReason(ctx, deliveryID); err != nil {
		s.logger.Error(ctx, "failed to clear a held delivery's reason",
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "delivery_id", Value: deliveryID},
			logging.Field{Key: "error", Value: err.Error()},
		)
	}
}

// recordUnrouted records a delivery that started nothing: under the no-run
// fallback, or because it asks for no work. Only a failed decision counts toward auto-pause, because with no
// fallback agent nothing else handles the deliveries it drops, and only when
// the failure is a configuration error (ADR Decision 11).
func (s *Service) recordUnrouted(ctx context.Context, t Trigger, deliveryID string, d *RoutingDecision) {
	reason := s.brand.ProductName() + " was not sure which agent fits, and the trigger has no fallback agent"
	switch {
	case d.Outcome == RouteOutcomeNoWork:
		reason = "the message asks for no work, so no run started"
	case d.Error != nil:
		reason = "the routing decision failed, and the trigger has no fallback agent"
	}
	s.outcomes.insert(ctx, &DeliveryRun{
		TenantID: t.TenantID, DeliveryID: deliveryID,
		TriggerID: t.ID, TriggerName: t.Name,
		Status: RunStatusUnrouted, Error: &reason,
	})
	if decisionErrorCounts(d.decideErr) {
		s.countFailure(ctx, t)
	}
	s.outcomes.derive(ctx, deliveryID)
}

// decisionErrorCounts reports whether a failed decision is a configuration error
// that will not fix itself: a missing scope or exhausted budget, a rejected
// request, or an unknown or disabled model. Gateway faults, rate limits and
// timeouts never count (ADR Decision 11).
func decisionErrorCounts(err error) bool {
	return errors.Is(err, inferenceclient.ErrForbidden) ||
		errors.Is(err, inferenceclient.ErrInvalidRequest) ||
		errors.Is(err, inferenceclient.ErrModelNotFound)
}

// route decides where a delivery goes and starts or joins the runs. The choice
// is recorded before any run starts, and a dispatch that finds one does not ask
// again (routers ADR, section 6). errs holds why each failed agent failed. A
// startAgainError means that the rest of the dispatch may be done later, and
// comes with the decision once there is one. Any other error means nothing was
// chosen, or a join by key failed.
func (s *Service) route(ctx context.Context, t Trigger, p PendingDelivery) (*RoutingDecision, map[string]error, error) {
	r := t.Routing
	if r == nil {
		return nil, nil, errNoRouting
	}
	ctx, cancelAll := context.WithTimeout(ctx, routedTimeout(t))
	defer cancelAll()
	tok, err := s.triggerToken(ctx, t)
	if err != nil {
		return nil, nil, &startAgainError{err}
	}
	prompt := renderPrompt(t, p.Fields)
	d, err := s.repo.GetRoutingDecision(ctx, p.DeliveryID, t.ID)
	if err != nil {
		return nil, nil, &startAgainError{fmt.Errorf("read the routing decision: %w", err)}
	}
	if d != nil {
		actCtx, cancel := context.WithTimeout(ctx, t.dispatchTimeout())
		defer cancel()
		adoptOldDecision(d)
		errs, execErr := s.execute(actCtx, t, tok, prompt, p, d)
		return d, errs, execErr
	}
	d = &RoutingDecision{
		DeliveryID: p.DeliveryID, TriggerID: t.ID, TenantID: t.TenantID, QuestionVersion: routingQuestionsVersion,
		Router: r.routerKind(), Preset: r.Confidence,
	}
	if settled, joinErr := s.joinFirst(ctx, t, tok, prompt, p, d); settled {
		return d, nil, joinErr
	}
	if d, tok, err = s.choose(ctx, t, tok, prompt, p, d); err != nil {
		return nil, nil, err
	}
	actCtx, cancel := context.WithTimeout(ctx, t.dispatchTimeout())
	defer cancel()
	errs, err := s.execute(actCtx, t, tok, prompt, p, d)
	return d, errs, err
}

// joinFirst renders the delivery's join key onto d and tries to join the run it
// names. settled reports that the key decided the delivery: joined, held for a
// starting run, or failed to join.
func (s *Service) joinFirst(ctx context.Context, t Trigger, tok, prompt string, p PendingDelivery, d *RoutingDecision) (settled bool, err error) {
	key, ok := renderJoinKey(t.Routing, p.Fields)
	if !ok {
		return false, nil
	}
	d.JoinKey = &key
	if !t.Routing.joins() {
		return false, nil
	}
	actCtx, cancel := context.WithTimeout(ctx, t.dispatchTimeout())
	defer cancel()
	joined, err := s.joinByKey(actCtx, t, tok, prompt, key, p.HoldCount, d, chainOf(p.Fields), linksFromFields(p.Fields), eventFromFields(p.Fields), senderFromFields(p.Fields))
	var hold *holdForStartingRun
	if errors.As(err, &hold) {
		return true, err
	}
	if !joined && err == nil {
		return false, nil
	}
	if err != nil && neverSent(err) && mayWait(t, p, err) {
		return true, &startAgainError{err}
	}
	// The message is sent already, so a failed write is only logged.
	if _, writeErr := s.repo.InsertRoutingDecision(context.WithoutCancel(ctx), d); writeErr != nil {
		s.logDecisionWrite(ctx, d, writeErr)
	}
	return true, err
}

// choose asks the router and records its choice, or the fallback, on d. It
// returns the decision that stands, which is another dispatcher's when that one
// chose first, and the token to act under.
func (s *Service) choose(ctx context.Context, t Trigger, tok, prompt string, p PendingDelivery, d *RoutingDecision) (*RoutingDecision, string, error) {
	choice, decideErr := s.decide(ctx, t, tok, prompt)
	if decideErr != nil {
		if t.Routing.FallbackAgentTypeID == nil && mayWait(t, p, decideErr) {
			// No agent takes what the router could not be asked about.
			return nil, "", &startAgainError{decideErr}
		}
		choice = fallbackChoice(t.Routing.FallbackAgentTypeID, FallbackDecisionFailed)
		d.Error, d.decideErr = new(decisionErrorText(decideErr)), decideErr
	}
	applyChoice(d, t.Routing, choice)
	if !startsNone(choice.outcome) {
		// The router may have taken a good part of the first token's life.
		if fresh, err := s.triggerToken(ctx, t); err == nil {
			tok = fresh
		} else {
			s.logger.Warn(ctx, "minting a token after the router answered failed; using the first one",
				logging.Field{Key: "trigger_id", Value: t.ID},
				logging.Field{Key: "error", Value: err.Error()},
			)
		}
	}
	if choice.outcome == RouteOutcomeNewRun || choice.outcome == RouteOutcomeFallbackRun {
		d.StartFields = startFields(t.PromptTemplate, p.Fields)
	}
	// No run starts on a choice that is not on record: a resumed dispatch would
	// ask again, and could start other agents beside the first ones.
	inserted, err := s.repo.InsertRoutingDecision(context.WithoutCancel(ctx), d)
	if err != nil {
		return nil, "", &startAgainError{fmt.Errorf("record the router's choice: %w", err)}
	}
	if inserted {
		return d, tok, nil
	}
	// Another dispatch of this delivery chose first. Its choice stands.
	if d, err = s.repo.GetRoutingDecision(ctx, p.DeliveryID, t.ID); err != nil || d == nil {
		return nil, "", &startAgainError{fmt.Errorf("read the routing decision: %w", cmp.Or(err, errNoDecisionRecord))}
	}
	return d, tok, nil
}

// adoptOldDecision completes a decision written before candidates were kept,
// which a dispatcher left behind across an upgrade. That dispatcher wrote it
// after it acted, so a run on it was started or joined already.
func adoptOldDecision(d *RoutingDecision) {
	if len(d.Candidates) > 0 || startsNone(d.Outcome) || d.AgentTypeID == nil {
		return
	}
	pick := RoutePick{AgentTypeID: *d.AgentTypeID, Chosen: true}
	if d.RunID != nil {
		pick.RunID, pick.Status = d.RunID, PickStarted
		if d.Outcome == RouteOutcomeJoinedRun {
			pick.Status = PickJoined
		}
	}
	d.Candidates = []RoutePick{pick}
}

// saveDecision writes what came of a recorded decision. A failed write is
// logged, and the run key in keelgate-agents still starts each agent once.
func (s *Service) saveDecision(ctx context.Context, d *RoutingDecision) {
	ctx = context.WithoutCancel(ctx)
	if err := s.repo.UpdateRoutingDecision(ctx, d); err != nil {
		s.logDecisionWrite(ctx, d, err)
	}
}

func (s *Service) logDecisionWrite(ctx context.Context, d *RoutingDecision, err error) {
	s.logger.Error(ctx, "failed to record routing decision",
		logging.Field{Key: "trigger_id", Value: d.TriggerID},
		logging.Field{Key: "delivery_id", Value: d.DeliveryID},
		logging.Field{Key: "error", Value: err.Error()},
	)
}

// execute starts or joins the run of each chosen candidate that has not got
// there yet, saving after each. It returns why the failed ones failed. One that
// met a passing fault stays open, and the error is then a startAgainError.
func (s *Service) execute(ctx context.Context, t Trigger, tok, prompt string, p PendingDelivery, d *RoutingDecision) (errs map[string]error, again error) {
	errs = map[string]error{}
	for i := range d.Candidates {
		pick := &d.Candidates[i]
		if !pick.Chosen || pick.Status != "" {
			continue
		}
		err := s.executePick(ctx, t, tok, prompt, p, d, pick)
		if waits, ok := errors.AsType[*startAgainError](err); ok {
			again = waits
		} else if err != nil {
			failPick(pick, errs, err)
			pick.RunID = nil
		}
		s.saveDecision(ctx, d)
	}
	return errs, again
}

// executePick joins the run of one chosen candidate or starts a new one, and
// notes what came of it on the pick and the decision.
func (s *Service) executePick(ctx context.Context, t Trigger, tok, prompt string, p PendingDelivery, d *RoutingDecision, pick *RoutePick) error {
	// A recorded choice may be older than the trigger's candidate list.
	if !t.Routing.isCandidate(pick.AgentTypeID) {
		return errNotCandidate
	}
	chain, links := chainOf(p.Fields), linksFromFields(p.Fields)
	event, sender := eventFromFields(p.Fields), senderFromFields(p.Fields)
	if d.Outcome == RouteOutcomeJoinedRun && pick.RunID != nil {
		err := s.joinRun(ctx, t, tok, *pick.RunID, prompt, p.DeliveryID, chain, links, event, sender)
		switch {
		case err == nil:
			pick.Status, d.RunID = PickJoined, pick.RunID
			return nil
		case runClosed(err):
			// Lost race: the run closed between the decision and the message,
			// so a new run of its agent takes the delivery (ADR Decision 15).
			d.Outcome, d.FallbackReason, pick.RunID = RouteOutcomeNewRun, new(FallbackRunClosed), nil
			d.StartFields = startFields(t.PromptTemplate, p.Fields)
		case neverSent(err) && mayWait(t, p, err):
			return &startAgainError{fmt.Errorf("join run: %w", err)}
		default:
			return fmt.Errorf("join run: %w", err)
		}
	}
	runID, err := s.startRunAs(ctx, t, tok, pick.AgentTypeID, prompt, p.DeliveryID, chain, links, event, sender)
	switch {
	case err == nil:
	case mayWait(t, p, err):
		return &startAgainError{err}
	default:
		return err
	}
	pick.Status, pick.RunID = PickStarted, &runID
	if d.RunID == nil {
		d.RunID = &runID
	}
	return nil
}

// decisionErrorText is an error as the decision keeps it: a choice that
// Postgres refuses to store starts nothing, the fallback included.
func decisionErrorText(err error) string {
	return truncateBytes(cleanText(err.Error()), maxDecisionErrorBytes)
}

func failedPickStatus(err error) string {
	if overLimit(err) {
		return PickOverLimit
	}
	return PickFailed
}

func failPick(pick *RoutePick, errs map[string]error, err error) {
	pick.Status, pick.Error = failedPickStatus(err), new(decisionErrorText(err))
	errs[pick.AgentTypeID] = err
}

// joinByKey joins the run the delivery's join key names, without a model call
// (ADR Decision 7). A run that is still starting returns holdForStartingRun
// while holds remain. joined is false when no open run matched, and the model
// decides; any other error is a join that failed.
func (s *Service) joinByKey(ctx context.Context, t Trigger, tok, prompt, key string, holds int16, d *RoutingDecision, chain eventChain, links runLinks, event *agentsclient.RunEventSummary, sender *agentsclient.RunSender) (joined bool, err error) {
	runID, agentID, ok := s.keyMatch(ctx, t, key)
	if !ok {
		return false, nil
	}
	err = s.joinRun(ctx, t, tok, runID, prompt, d.DeliveryID, chain, links, event, sender)
	switch {
	case err == nil:
		d.Outcome, d.KeyMatched, d.AgentTypeID, d.RunID = RouteOutcomeJoinedRun, true, &agentID, &runID
		d.Candidates = []RoutePick{{AgentTypeID: agentID, Chosen: true, Status: PickJoined, RunID: &runID}}
		return true, nil
	case errors.Is(err, agentsclient.ErrRunStarting) && holds < startingRunHolds:
		return false, &holdForStartingRun{runID: runID}
	case runClosed(err), errors.Is(err, agentsclient.ErrRunStarting):
		return false, nil
	default:
		err = fmt.Errorf("join run: %w", err)
		d.Outcome, d.KeyMatched, d.AgentTypeID = RouteOutcomeJoinedRun, true, &agentID
		d.Candidates = []RoutePick{{AgentTypeID: agentID, Chosen: true, Status: failedPickStatus(err), Error: new(decisionErrorText(err))}}
		return false, err
	}
}

// applyChoice records a model decision, or its fallback, on the decision.
func applyChoice(d *RoutingDecision, r *RoutingConfig, choice routeChoice) {
	d.Model = &r.Model
	if r.routerKind() == RouterDecision {
		d.Threshold = new(r.threshold())
	}
	d.Candidates = withPicks(choice, r.Candidates)
	if choice.outcome == RouteOutcomeJoinedRun {
		for i := range d.Candidates {
			if d.Candidates[i].Chosen {
				d.Candidates[i].RunID = &choice.run.ID
			}
		}
	}
	d.Outcome, d.Scores = choice.outcome, choice.scores
	d.Probability, d.Confidence = choice.probability, choice.confidence
	if choice.agentTypeID != "" {
		d.AgentTypeID = &choice.agentTypeID
	}
	if choice.fallbackReason != "" {
		d.FallbackReason = &choice.fallbackReason
	}
}

// keyMatch finds the run a delivery's join key names. A match on an agent that
// is no longer a candidate is ignored.
func (s *Service) keyMatch(ctx context.Context, t Trigger, key string) (runID, agentTypeID string, ok bool) {
	runID, agentTypeID, found, err := s.repo.LatestJoinKeyRun(ctx, t.TenantID, t.ID, key)
	if err != nil {
		s.logger.Error(ctx, "join key lookup failed; the decision model decides",
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return "", "", false
	}
	if !found || !t.Routing.isCandidate(agentTypeID) {
		return "", "", false
	}
	return runID, agentTypeID, true
}

// decide asks the decision model where the delivery goes. Any error leaves the
// delivery to the fallback.
func (s *Service) decide(ctx context.Context, t Trigger, tok, prompt string) (routeChoice, error) {
	r := t.Routing
	if s.decisions == nil {
		return routeChoice{}, errNoDecisionClient
	}
	ctx, cancel := context.WithTimeout(ctx, routerTimeout)
	defer cancel()
	agents, err := s.candidateAgents(ctx, t, tok)
	if err != nil {
		return routeChoice{}, err
	}

	// No joinable run, for any reason, leaves the agent question to decide.
	var runs []agentsclient.Run
	if r.joins() {
		if runs, err = s.joinableRuns(ctx, r, tok); err != nil {
			s.logger.Warn(ctx, "listing joinable runs failed; routing among the candidate agents only",
				logging.Field{Key: "trigger_id", Value: t.ID},
				logging.Field{Key: "error", Value: err.Error()},
			)
			runs = nil
		}
	}

	var q routingQuestions
	if r.Multiple && r.routerKind() == RouterDecision {
		q = buildMultiQuestions(r.Model, prompt, agents)
	} else {
		q = buildRoutingQuestions(r.Model, prompt, agents, runs, s.runStartFields(ctx, t, runs))
	}
	if r.routerKind() == RouterChat {
		reply, chatErr := s.askChat(ctx, t, tok, q, prompt)
		if chatErr != nil {
			return routeChoice{}, chatErr
		}
		return decideChat(q, reply, r), nil
	}
	var resp inferenceclient.SystemOneResponse
	err = s.retryYoungGrant(ctx, t, inferenceclient.ErrForbidden, func() error {
		var callErr error
		resp, callErr = s.decisions.SystemOne(ctx, tok, q.request)
		return callErr
	})
	if err != nil {
		return routeChoice{}, fmt.Errorf("decision model: %w", err)
	}
	if r.Multiple {
		return decideMulti(q, resp, r)
	}
	return decideRoute(q, resp, r.threshold(), r.FallbackAgentTypeID)
}

// candidateAgents reads the candidates the token may see, in the trigger's order.
func (s *Service) candidateAgents(ctx context.Context, t Trigger, tok string) ([]agentsclient.AgentType, error) {
	r := t.Routing
	caller := agentsclient.Caller{Bearer: tok}
	types, err := s.agents.ListAgentTypesByIDs(ctx, caller, r.Candidates)
	if err != nil {
		// Without the batch read the agents are described by name and description only.
		s.logger.Warn(ctx, "reading candidate access failed; describing the candidate agents without it",
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		if types, err = s.agents.ListAgentTypes(ctx, caller); err != nil {
			return nil, fmt.Errorf("list candidate agents: %w", err)
		}
	}
	byID := make(map[string]agentsclient.AgentType, len(types))
	for _, at := range types {
		byID[at.ID] = at
	}
	var agents []agentsclient.AgentType
	for _, id := range r.Candidates {
		if at, ok := byID[id]; ok {
			agents = append(agents, at)
		}
	}
	if len(agents) == 0 {
		return nil, errNoCandidateAgents
	}
	return agents, nil
}

// runStartFields reads what the joinable runs were started from, keyed by
// delivery id. A failed read leaves the runs described without it.
func (s *Service) runStartFields(ctx context.Context, t Trigger, runs []agentsclient.Run) map[string]map[string]string {
	var ids []string
	for _, run := range runs {
		if run.StartedBy != nil && run.StartedBy.DeliveryID != "" {
			ids = append(ids, run.StartedBy.DeliveryID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	fields, err := s.repo.StartFieldsByDelivery(ctx, t.TenantID, t.ID, ids)
	if err != nil {
		s.logger.Warn(ctx, "reading run start fields failed; describing runs without them",
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return nil
	}
	return fields
}

// joinableRuns lists the open, trigger-started runs of the candidate agents,
// newest first and at most maxJoinableRuns (ADR Decisions 6 and 12). The
// filters are applied again here so a looser server cannot widen the set.
func (s *Service) joinableRuns(ctx context.Context, r *RoutingConfig, tok string) ([]agentsclient.Run, error) {
	listed, err := s.agents.ListRuns(ctx, tok, agentsclient.ListRunsQuery{
		AgentTypeIDs:     r.Candidates,
		States:           joinableRunStates,
		StartedByTrigger: true,
		Limit:            maxJoinableRuns,
	})
	if err != nil {
		return nil, fmt.Errorf("list joinable runs: %w", err)
	}
	var runs []agentsclient.Run
	for _, run := range listed {
		if run.StartedBy != nil && r.isCandidate(run.AgentTypeID) && (run.State == "active" || run.State == "idle") {
			runs = append(runs, run)
		}
		if len(runs) == maxJoinableRuns {
			break
		}
	}
	return runs, nil
}

// runClosed reports whether a join failed because the run no longer takes messages.
func runClosed(err error) bool {
	return errors.Is(err, agentsclient.ErrRunNotAcceptingMessages) || errors.Is(err, agentsclient.ErrRunNotFound)
}

// joinRun sends the delivery's prompt to a run as a trigger message.
func (s *Service) joinRun(ctx context.Context, t Trigger, tok, runID, prompt, deliveryID string, chain eventChain, links runLinks, event *agentsclient.RunEventSummary, sender *agentsclient.RunSender) error {
	return s.agents.SendRunMessage(ctx, tok, runID, agentsclient.SendRunMessageRequest{
		Content:      prompt,
		TriggerID:    t.ID,
		TriggerName:  t.Name,
		DeliveryID:   deliveryID,
		CausedBy:     chain.causedBy,
		ChainDepth:   chain.depth,
		LinkRunID:    chain.linkRun,
		LinkRunAgent: chain.linkAgent,
		Sources:      links.sources,
		References:   links.references,
		Event:        event,
		Sender:       senderOf(t, sender),
	})
}
