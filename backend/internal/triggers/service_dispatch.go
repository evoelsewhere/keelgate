package triggers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.opentelemetry.io/otel/trace"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// ─── Admission-controlled dispatch ───────────────────────────────────────────

// admit routes a matched trigger's fire through admission rather than starting
// it directly, recording the outcome when it is not admitted.
//
// Returns true when the fire was queued and will dispatch. Everything goes
// through the queue, so a fire the platform acknowledged survives a restart.
// admit runs one matched trigger through admission and records the outcome when
// it is not queued. It returns whether the fire was queued, and — separately —
// a non-nil error ONLY when admission failed for an infrastructure reason (a
// database or transaction fault). A genuine ceiling refusal or a paused trigger
// is (false, nil): the fire was handled, just not queued. Keeping the two apart
// is what lets a synchronous caller answer a manual fire with 429 "busy, retry"
// for a real refusal and 500 for an infrastructure fault, rather than telling a
// caller to retry a fire that failed because Postgres was down.
func (s *Service) admit(ctx context.Context, t Trigger, deliveryID string, fields map[string]string) (bool, error) {
	if s.admission == nil {
		return false, nil
	}
	result, err := s.admission.Admit(ctx, t, deliveryID, fields)
	if err != nil {
		s.logger.Error(ctx, "admission failed",
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "delivery_id", Value: deliveryID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		// Insert without deriving: the caller derives once it knows whether
		// anything else was admitted for this delivery.
		s.outcomes.insert(ctx, &DeliveryRun{
			TenantID: t.TenantID, DeliveryID: deliveryID,
			TriggerID: t.ID, TriggerName: t.Name,
			Status: RunStatusDropped, Error: new(err.Error()),
		})
		return false, err
	}
	switch result {
	case AdmitEnqueued:
		return true, nil
	case AdmitSettled:
		return false, nil
	}
	s.outcomes.insert(ctx, &DeliveryRun{
		TenantID: t.TenantID, DeliveryID: deliveryID,
		TriggerID: t.ID, TriggerName: t.Name,
		Status: result.RunStatus(), Error: new(admissionReason(result)),
	})
	return false, nil
}

// admissionReason explains a non-admitted outcome in the terms an admin needs.
func admissionReason(r AdmissionResult) string {
	switch r {
	case AdmitSuperseded:
		return "replaced by a newer fire before this one ran"
	case AdmitPaused:
		return "the trigger was auto-paused after repeated failures"
	case AdmitDropped:
		return "the trigger is at its concurrency limit"
	default:
		return ""
	}
}

// DispatchPending starts the run for a fire the worker has claimed.
//
// The trigger is re-read rather than carried on the queue row: it may have been
// disabled, retargeted or auto-paused while this fire waited, and acting on
// stale configuration is exactly what an admin turning something off is trying
// to prevent.
//
// held reports a fire that is back in the queue, to wait for a starting run or for
// a platform fault to pass, or one this worker no longer claims; the worker must
// not release it in either case. An error means the database could not be
// reached: the worker puts the fire back.
func (s *Service) DispatchPending(ctx context.Context, p PendingDelivery) (held bool, err error) {
	t, err := s.repo.GetTrigger(ctx, p.TenantID, p.TriggerID)
	if err != nil {
		s.logger.Error(ctx, "pending dispatch: trigger could not be read",
			logging.Field{Key: "trigger_id", Value: p.TriggerID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		// A failed read says nothing about the trigger. Only one that does not
		// exist costs the fire.
		if !errors.Is(err, ErrTriggerNotFound) {
			return false, fmt.Errorf("read trigger: %w", err)
		}
		// No name to record: the trigger is gone, which is the one case where
		// the id is genuinely all there is.
		s.outcomes.record(ctx, &DeliveryRun{
			TenantID: p.TenantID, DeliveryID: p.DeliveryID, TriggerID: p.TriggerID,
			Status: RunStatusDropped, Error: new("trigger no longer available"),
		})
		return false, nil
	}
	// The worker's dispatch span only knows the id; the name comes with the read.
	trace.SpanFromContext(ctx).SetAttributes(observability.TriggerNameKey.String(t.Name))
	if time.Since(p.EnqueuedAt) >= minRetryDelay {
		// It may have waited for a fault to pass, and says so.
		s.clearHoldReason(ctx, *t, p.DeliveryID)
	}
	// A fire that was queued before the tenant was suspended starts no run.
	if s.inactive(p.TenantID) {
		s.outcomes.record(ctx, &DeliveryRun{
			TenantID: p.TenantID, DeliveryID: p.DeliveryID,
			TriggerID: p.TriggerID, TriggerName: t.Name,
			Status: RunStatusDropped,
			Error:  new("the organization was suspended while this fire was waiting"),
		})
		return false, nil
	}
	if !t.Enabled {
		s.outcomes.record(ctx, &DeliveryRun{
			TenantID: p.TenantID, DeliveryID: p.DeliveryID,
			TriggerID: p.TriggerID, TriggerName: t.Name,
			Status: RunStatusDropped,
			Error:  new("trigger was disabled while this fire was waiting"),
		})
		return false, nil
	}
	if t.SourceMissing {
		s.outcomes.record(ctx, &DeliveryRun{
			TenantID: p.TenantID, DeliveryID: p.DeliveryID,
			TriggerID: p.TriggerID, TriggerName: t.Name,
			Status: RunStatusDropped,
			Error:  new("the trigger's source was deleted while this fire was waiting"),
		})
		return false, nil
	}

	if t.TargetKind == TargetKindMessage {
		return s.dispatchMessage(ctx, *t, p)
	}
	if p.Fields[lostRunField] != "" {
		return s.dispatchLostRun(ctx, *t, p)
	}
	if p.AlertStarts != nil {
		var settled bool
		if p, settled, held, err = s.dispatchAlertAndJoin(ctx, *t, p); settled || err != nil {
			return held, err
		}
	}
	if t.TargetKind == TargetKindRouted {
		return s.dispatchRouted(ctx, *t, p)
	}

	// The timeout bounds the start request, which returns once keelgate-agents has
	// queued the run. A run that later fails to start does not reach this outcome.
	dispatchCtx, cancel := context.WithTimeout(ctx, t.dispatchTimeout())
	defer cancel()

	runID, err := s.startRunForTriggerWithFields(dispatchCtx, *t, p.DeliveryID, p.Fields)
	if err != nil {
		// Safe to ask again: a delivery starts one run of an agent.
		if mayWait(*t, p, err) {
			return true, s.waitToStart(ctx, *t, p, err)
		}
		s.recordDispatchFailure(ctx, *t, p.DeliveryID, err)
		return false, nil
	}
	s.recordStarted(ctx, *t, p.DeliveryID, RunStatusDispatched, runID)
	return false, nil
}

// dispatchAlertAndJoin dispatches a message of an alert that a worker has
// claimed, and returns the message that is to start a run. settled reports that
// none does, and held that the message went back to the queue, or is in it
// already and no longer this worker's to remove.
//
// A fire that starts a run first takes in what arrived of its alert while it was
// being started, as one that was never claimed does when it waits. A recovery
// that takes its place, in cancel mode, is dispatched in the fire's stead, and
// starts nothing.
func (s *Service) dispatchAlertAndJoin(ctx context.Context, t Trigger, p PendingDelivery) (PendingDelivery, bool, bool, error) {
	if settled, held, err := s.dispatchAlert(ctx, t, p); settled || err != nil {
		return p, settled, held, err
	}
	waiting, gone, landed := s.takesInWhatArrived(ctx, t, p)
	s.outcomes.recordEach(ctx, landed)
	if gone {
		// The claim was lost while this fire was being dispatched. It starts no run here, and its
		// row stays where it is: whoever holds it now dispatches it and records its outcome.
		return waiting, true, true, nil
	}
	if !deref(waiting.AlertStarts) {
		settled, held, err := s.dispatchAlert(ctx, t, waiting)
		return waiting, settled, held, err
	}
	return waiting, false, false, nil
}

// recordDispatchFailure records a start or join that failed, and counts it
// toward auto-pause when the failure is the trigger's own.
func (s *Service) recordDispatchFailure(ctx context.Context, t Trigger, deliveryID string, err error) {
	s.recordFailedDispatch(ctx, t, deliveryID, err)
	s.noteFailure(ctx, t, err)
}

// recordFailedDispatch is recordDispatchFailure without the count.
func (s *Service) recordFailedDispatch(ctx context.Context, t Trigger, deliveryID string, err error) {
	fields := []logging.Field{
		{Key: "trigger_id", Value: t.ID}, {Key: "delivery_id", Value: deliveryID}, {Key: "error", Value: err.Error()},
	}
	if errors.Is(err, agentsclient.ErrTicketLimit) {
		s.logger.Info(ctx, "a ticket limit held a delivery back", fields...)
	} else {
		observability.RecordFailure(trace.SpanFromContext(ctx), err, errDispatchFailed)
		s.logger.Error(ctx, "pending dispatch failed", fields...)
	}
	// The outcome, the delivery's one-line reason and its derived status commit
	// with the failure event. The auto-pause count is its own write.
	if recErr := s.repo.RecordDispatchFailure(ctx, &DeliveryRun{
		ID: newID(), TenantID: t.TenantID, DeliveryID: deliveryID,
		TriggerID: t.ID, TriggerName: t.Name,
		Status: runStatusForDispatchError(err), Error: new(cleanText(err.Error())),
	}, dispatchFailureReason(err)); recErr != nil {
		s.logger.Error(ctx, "failed to record dispatch failure",
			logging.Field{Key: "delivery_id", Value: deliveryID},
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "error", Value: recErr.Error()},
		)
		// The delivery must not read as in progress when the transaction failed.
		s.recordFailure(ctx, deliveryID, cleanText(err.Error()))
	} else {
		// RecordDispatchFailure writes the row in its own transaction, past the
		// outcome recorder, so it is counted here.
		s.outcomes.count(ctx, &DeliveryRun{
			TenantID: t.TenantID, TriggerID: t.ID, Status: runStatusForDispatchError(err),
		})
	}
}

// recordedOutcomes are the outcomes the delivery already holds for the trigger,
// which a dispatcher that died left behind. A failed read reads as none.
func (s *Service) recordedOutcomes(ctx context.Context, t Trigger, deliveryID string) []DeliveryRun {
	all, err := s.repo.ListDeliveryRunsForDeliveries(ctx, t.TenantID, []string{deliveryID})
	if err != nil {
		s.logger.Warn(ctx, "reading recorded outcomes failed",
			logging.Field{Key: "delivery_id", Value: deliveryID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return nil
	}
	return slices.DeleteFunc(all[deliveryID], func(r DeliveryRun) bool { return r.TriggerID != t.ID })
}

// recordStarted records a delivery that started or joined runID. status is
// RunStatusDispatched for a new run and RunStatusJoined for a joined one. An
// outcome a dead dispatcher left behind is not written again, but what follows
// it may be missing, and writing that twice changes nothing.
func (s *Service) recordStarted(ctx context.Context, t Trigger, deliveryID, status, runID string) {
	ctx = observability.WithRun(ctx, runID)
	recorded := s.recordedOutcomes(ctx, t, deliveryID)
	if i := slices.IndexFunc(recorded, func(r DeliveryRun) bool { return deref(r.RunID) == runID }); i >= 0 {
		if recorded[i].Status == RunStatusNoWork || recorded[i].Status == RunStatusFailed {
			// The command of the schedule came to its end before a dead dispatcher's fire was taken again.
			return
		}
	} else {
		s.outcomes.insert(ctx, &DeliveryRun{
			TenantID: t.TenantID, DeliveryID: deliveryID,
			TriggerID: t.ID, TriggerName: t.Name,
			Status: status, RunID: &runID,
		})
	}
	_ = s.repo.UpdateDeliveryOutcome(ctx, deliveryID, StatusDispatched, &t.ID, &runID, nil)
	// With a command first, what it finds decides.
	if !t.checksFirst() {
		s.noteSuccess(ctx, t)
	}
	s.outcomes.derive(ctx, deliveryID)
	s.feedback.started(ctx, t.TenantID, deliveryID, runID, t.AgentSlug, status == RunStatusDispatched)

	s.logger.Info(ctx, "trigger dispatched delivery",
		logging.Field{Key: "trigger_id", Value: t.ID},
		logging.Field{Key: "run_id", Value: runID},
		logging.Field{Key: "delivery_id", Value: deliveryID},
		logging.Field{Key: "status", Value: status},
	)
}

// orphanOutcome is the audit row for a waiting fire the worker collected because
// its trigger can no longer run it.
//
// The row is written for the same reason every other refusal is: work the
// platform accepted and then did not do has to be visible in the delivery
// history. Deleting the queue row alone would leave a delivery marked
// 'verified' forever, which reads as still in progress.
func orphanOutcome(o OrphanedPending) *DeliveryRun {
	reason := "the trigger was deleted while this fire was waiting"
	status := RunStatusCancelled
	if o.TriggerExists {
		reason = "the trigger was disabled while this fire was waiting"
		status = RunStatusDropped
	}
	return &DeliveryRun{
		TenantID: o.TenantID, DeliveryID: o.DeliveryID,
		TriggerID: o.TriggerID, TriggerName: o.TriggerName,
		Status: status, Error: &reason,
	}
}

// noteFailure counts a failure toward auto-pause and disables the trigger once
// it has failed enough times in a row.
//
// A policy denial counts as a failure: a trigger whose grant was revoked would
// otherwise be denied forever and never pause, which is precisely the case
// auto-pause exists for. Admission rejections do not reach here — dropping a
// fire at the ceiling is the configuration working, not the trigger breaking.
//
// A platform fault does NOT count. Auto-pause exists to stop a trigger that is
// itself broken, and it costs a human a manual re-enable to undo. When
// keelgate-agents is the thing failing, every trigger in the tenant is failing at
// once through no fault of its own: counting that would pause the entire estate
// during a capacity blip and leave someone re-enabling each one by hand.
func (s *Service) noteFailure(ctx context.Context, t Trigger, cause error) {
	if !countsTowardAutoPause(cause) {
		return
	}
	s.countFailure(ctx, t)
}

// countFailure bumps the failure counter, which every trigger shows, and
// auto-pauses a trigger that allows it at the threshold.
func (s *Service) countFailure(ctx context.Context, t Trigger) {
	n, err := s.repo.BumpConsecutiveFailures(ctx, t.ID)
	if err != nil {
		s.logger.Error(ctx, "failed to count trigger failure",
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return
	}
	if !t.AutopauseEnabled || n < autoPauseThreshold {
		return
	}
	if err := s.repo.AutoPause(ctx, t.ID); err != nil {
		s.logger.Error(ctx, "failed to auto-pause trigger",
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return
	}
	s.metrics.recordAutoPause(ctx)
	s.logger.Warn(ctx, "auto-paused trigger after consecutive failures",
		logging.Field{Key: "trigger_id", Value: t.ID},
		logging.Field{Key: "consecutive_failures", Value: n},
	)
	// Anything still waiting would fail the same way. Drop it visibly rather
	// than leaving it to drain against a trigger the platform just disabled.
	if s.admission != nil {
		_, _ = s.admission.Drain(ctx, t, "the trigger was auto-paused after repeated failures")
	}
}

// noteSuccess clears the failure counter. Consecutive means consecutive: one
// success is enough to say the trigger is working again.
func (s *Service) noteSuccess(ctx context.Context, t Trigger) {
	if err := s.repo.ResetConsecutiveFailures(ctx, t.ID); err != nil {
		s.logger.Error(ctx, "failed to reset trigger failure counter",
			logging.Field{Key: "trigger_id", Value: t.ID},
			logging.Field{Key: "error", Value: err.Error()},
		)
	}
}

// applyEnabledFields sets the in-memory state a toggle implies, so the write
// that follows carries it. Pure: no collaborators, nothing persisted.
//
// Both directions clear the auto-pause marker. Re-enabling clears it because an
// admin turning a trigger back on has decided the cause is fixed. Disabling
// clears it because an explicit "off" is a person's decision and must not keep
// presenting as the platform's — which is the difference between recording a
// refused fire and recording nothing at all.
func applyEnabledFields(t *Trigger, enabled bool) {
	t.Enabled = enabled
	t.AutoPausedAt = nil
}
