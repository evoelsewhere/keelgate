package triggers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// Running a delivery again, once, whose run the platform cut off.

// The fields of a queued fire that runs a lost run again. The placeholder grammar cannot name them.
const (
	lostRunField   = "$lost_run"
	lostAgentField = "$lost_run_agent"
	lostSlugField  = "$lost_run_agent_slug"
)

// Reasons recorded on a delivery whose lost run is not started again.
const (
	reasonLostNewerWaits  = "the run was lost and not started again: a newer fire of the trigger waits"
	reasonLostOptionOff   = "the run was lost and not started again: the trigger's option was turned off"
	reasonLostOtherTarget = "the run was lost and not started again: the trigger does not start its agent any more"
)

// lostRun is a trigger's first run for a delivery that the platform cut off.
type lostRun struct {
	RunID, TenantID, TriggerID, DeliveryID string
}

// lostRunStore keeps which lost runs were queued to run again.
type lostRunStore interface {
	// QueueLostRun marks the run as run again and queues p, in one step. It does neither for a run marked before, or
	// one whose delivery is gone, and marked is then false. With yield, a newer fire that waits for the trigger keeps p
	// out of the queue, and newer is that fire's delivery.
	QueueLostRun(ctx context.Context, lost lostRun, p *PendingDelivery, yield bool) (marked bool, newer string, err error)
	// MoveRoutedRun makes the delivery's routing decision name the run that took the lost one's place, so that later
	// deliveries with its join key join that one.
	MoveRoutedRun(ctx context.Context, lost lostRun, runID string) error
}

// runAgainAfterLoss queues a delivery once more when the event says that the platform cut its first run off and the
// trigger asks for it. An event read twice, by a restarted or a second process, queues nothing more, and neither does
// the loss of the second run. An error means the event must be read again.
func (s *Service) runAgainAfterLoss(ctx context.Context, head eventHead, envelope []byte) error {
	if events.Type(head.Type) != events.RunFailed {
		return nil
	}
	var ev struct {
		Data struct {
			Entity events.RunPayload `json:"entity"`
		} `json:"data"`
	}
	if json.Unmarshal(envelope, &ev) != nil {
		return nil
	}
	run := ev.Data.Entity
	if !run.CutOff || run.ID == "" || run.RerunOf != "" || run.TriggerID == "" || run.DeliveryID == "" {
		return nil
	}
	t, err := s.repo.GetTrigger(ctx, head.Tenant, run.TriggerID)
	if errors.Is(err, ErrTriggerNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the trigger of a lost run: %w", err)
	}
	if !t.RunAgainOnLoss {
		return nil
	}
	lost := lostRun{RunID: run.ID, TenantID: head.Tenant, TriggerID: t.ID, DeliveryID: run.DeliveryID}
	return s.repo.InTransaction(ctx, func(ctx context.Context) error {
		marked, newer, err := s.repo.QueueLostRun(ctx, lost, &PendingDelivery{
			ID: newID(), TenantID: lost.TenantID, TriggerID: lost.TriggerID, DeliveryID: lost.DeliveryID,
			Fields:      map[string]string{lostRunField: run.ID, lostAgentField: run.AgentID, lostSlugField: run.Agent},
			TraceParent: observability.TraceParent(ctx),
		}, t.Overflow == OverflowReplace)
		if err != nil || !marked {
			return err
		}
		if newer != "" {
			s.outcomes.record(ctx, &DeliveryRun{
				TenantID: t.TenantID, DeliveryID: lost.DeliveryID, TriggerID: t.ID, TriggerName: t.Name,
				Status: RunStatusSuperseded, Error: new(reasonLostNewerWaits), SupersededBy: &newer,
			})
			return nil
		}
		s.logger.Info(ctx, "queued a delivery again after its run was lost",
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "delivery_id", Value: lost.DeliveryID},
			logging.Field{Key: "run_id", Value: run.ID},
		)
		return nil
	})
}

// startsAgent reports whether the trigger starts the agent as it is configured now.
func (t *Trigger) startsAgent(agentTypeID string) bool {
	if t.TargetKind == TargetKindRouted {
		return t.Routing != nil && t.Routing.isCandidate(agentTypeID)
	}
	return t.AgentTypeID == agentTypeID
}

// dispatchLostRun starts the second run of a queued fire that runs a lost run again. keelgate-agents takes the message,
// sender and links from the first run, and starts one such run however often it is asked.
func (s *Service) dispatchLostRun(ctx context.Context, t Trigger, p PendingDelivery) (held bool, err error) {
	refuse := func(reason string) {
		s.outcomes.record(ctx, &DeliveryRun{
			TenantID: t.TenantID, DeliveryID: p.DeliveryID, TriggerID: t.ID, TriggerName: t.Name,
			Status: RunStatusDropped, Error: &reason,
		})
	}
	agent := p.Fields[lostAgentField]
	switch {
	case !t.RunAgainOnLoss:
		refuse(reasonLostOptionOff)
		return false, nil
	case !t.startsAgent(agent):
		refuse(reasonLostOtherTarget)
		return false, nil
	}
	startCtx, cancel := context.WithTimeout(ctx, t.dispatchTimeout())
	defer cancel()
	runID, err := s.startAgain(startCtx, t, agent, p)
	switch {
	case errors.Is(err, agentsclient.ErrRerunRefused):
		refuse("the run was lost and not started again: " + cleanText(err.Error()))
		return false, nil
	case err != nil && fresh(p) && passingFault(err):
		// Also for a trigger that refuses at its limit: nobody stands there waiting for this answer.
		return true, s.waitToStart(ctx, t, p, err)
	case err != nil:
		s.recordDispatchFailure(ctx, t, p.DeliveryID, err)
		return false, nil
	}
	t.AgentSlug = p.Fields[lostSlugField]
	s.recordStarted(ctx, t, p.DeliveryID, RunStatusDispatched, runID)
	if t.TargetKind != TargetKindRouted {
		return false, nil
	}
	lost := lostRun{RunID: p.Fields[lostRunField], TenantID: t.TenantID, TriggerID: t.ID, DeliveryID: p.DeliveryID}
	if err := s.repo.MoveRoutedRun(ctx, lost, runID); err != nil {
		// The run started. Later deliveries with its key start a run of their own.
		s.logger.Error(ctx, "failed to name the second run on the routing decision",
			logging.Field{Key: "delivery_id", Value: p.DeliveryID}, logging.Field{Key: "error", Value: err.Error()})
	}
	return false, nil
}

// startAgain asks keelgate-agents for the second run, as the trigger.
func (s *Service) startAgain(ctx context.Context, t Trigger, agentTypeID string, p PendingDelivery) (string, error) {
	tok, err := s.triggerToken(ctx, t)
	if err != nil {
		return "", err
	}
	run, err := s.agents.StartRun(ctx, tok, agentsclient.StartRunRequest{
		AgentTypeID: agentTypeID, TriggerID: t.ID, TriggerName: t.Name, TriggerKind: t.Kind, DeliveryID: p.DeliveryID,
		TriggerIdleTimeoutSecs: t.IdleTimeoutSecs(), RerunOf: p.Fields[lostRunField],
	})
	if err != nil {
		return "", fmt.Errorf("start run: %w", err)
	}
	return run.ID, nil
}
