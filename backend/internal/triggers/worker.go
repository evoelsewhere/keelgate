package triggers

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

var triggersTracer = otel.Tracer("github.com/evoelsewhere/keelgate/backend/internal/triggers")

// Static span statuses for a failed fire and for failed claim upkeep around it.
var (
	errDispatchFailed   = errors.New("trigger dispatch failed")
	errClaimMaintenance = errors.New("pending claim maintenance failed")
)

// workerStore is the queue the worker drains, and the transaction it removes
// orphaned fires in.
type workerStore interface {
	PendingQueue
	txRunner
}

// Worker drains the pending-delivery queue.
//
// Every fire is durably queued before it dispatches, so this is the only thing
// that starts runs. That is the point: a fire the platform acknowledged survives
// a restart and starts when the process comes back, rather than disappearing
// between the acknowledgement and the dispatch.
type Worker struct {
	svc    *Service
	repo   workerStore
	logger logging.Logger

	// interval is how often the queue is polled. Short because it is the
	// latency between a fire being accepted and its run starting, and the query
	// is a cheap indexed claim that returns nothing when idle.
	interval time.Duration
	// batch bounds how many fires one tick claims, so a burst is drained
	// steadily rather than in one thundering herd against the agent API.
	batch int
	// sweepEvery is how many ticks pass between housekeeping sweeps (reclaiming
	// stranded claims, collecting orphaned fires). Both scan the whole queue
	// table, and neither is urgent: the stale-claim window is fifteen minutes,
	// and an orphaned fire is already never going to run. Running them every
	// second cost two table scans a second to fix conditions measured in
	// minutes.
	sweepEvery int
	// ticks counts polls since start, so the sweep can run on its own cadence.
	// Only the single poll goroutine touches it.
	ticks int

	// mu guards lanes and held. A lane is the claimed fires of one trigger, which
	// dispatch one at a time and in order: a fire can join the run the one before
	// it started. Lanes run beside each other, so a trigger whose router model
	// takes a minute holds up no other trigger.
	mu    sync.Mutex
	lanes map[string][]PendingDelivery
	// held counts the fires in all lanes, at most maxHeld.
	held    int
	maxHeld int
	running sync.WaitGroup
	// returns are claimed fires that were not started and go back to the queue.
	returns []pendingReturn

	stopped chan struct{}
}

// pendingReturn is a claimed fire to put back, claimable again after delay.
type pendingReturn struct {
	fire  PendingDelivery
	delay time.Duration
	since time.Time
}

const (
	// unreadableTriggerDelay is how long a fire whose trigger could not be read waits.
	unreadableTriggerDelay = 10 * time.Second
	// returnWindow bounds the retries of putting a fire back. It ends well before
	// the stale-claim sweep may hand the fire to another worker.
	returnWindow = 2 * time.Minute
	// claimTimeout bounds a claim, which shutdown does not cut.
	claimTimeout = 30 * time.Second
)

// NewWorker constructs the pending-delivery worker.
func NewWorker(svc *Service, repo workerStore, logger logging.Logger) *Worker {
	return &Worker{
		svc:        svc,
		repo:       repo,
		logger:     logger,
		interval:   time.Second,
		batch:      16,
		sweepEvery: 30,
		lanes:      map[string][]PendingDelivery{},
		maxHeld:    256,
		stopped:    make(chan struct{}),
	}
}

// Start runs the poll loop until ctx is canceled.
func (w *Worker) Start(ctx context.Context) {
	go func() {
		defer close(w.stopped)
		defer w.finish(ctx)
		ticker := time.NewTicker(w.interval)
		defer ticker.Stop()

		w.logger.Info(ctx, "trigger delivery worker started")
		for {
			select {
			case <-ctx.Done():
				w.logger.Info(ctx, "trigger delivery worker stopped")
				return
			case <-ticker.C:
				w.poll(ctx)
			}
		}
	}()
}

// Wait blocks until the poll loop and every lane have ended or the grace context
// expires. A dispatch already in flight when shutdown was signaled runs to
// completion on its own detached context (see runLane), so nothing cuts it.
// Claimed fires that were not started are back in the queue.
func (w *Worker) Wait(ctx context.Context) {
	select {
	case <-w.stopped:
	case <-ctx.Done():
	}
}

// finish puts back what waits behind the dispatches in flight, then waits for
// those. The first part comes at once, as a dispatch may outlast the shutdown.
func (w *Worker) finish(ctx context.Context) {
	w.mu.Lock()
	for triggerID, fires := range w.lanes {
		if len(fires) > 1 {
			w.lanes[triggerID] = fires[:1]
			w.held -= len(fires) - 1
			w.returnLocked(fires[1:], 0)
		}
	}
	w.mu.Unlock()
	w.giveBack(ctx)
	w.running.Wait()
	w.giveBack(ctx)
}

// returnLocked notes claimed fires that were not started. The caller holds mu.
func (w *Worker) returnLocked(fires []PendingDelivery, delay time.Duration) {
	now := time.Now()
	for _, p := range fires {
		w.returns = append(w.returns, pendingReturn{fire: p, delay: delay, since: now})
	}
}

// giveBack puts the noted fires back in the queue, so that they wait for the
// next poll and not for the stale-claim sweep. A failed write is tried again on
// the next poll for returnWindow. It reports whether none is left.
func (w *Worker) giveBack(ctx context.Context) bool {
	w.mu.Lock()
	returns := w.returns
	w.returns = nil
	w.mu.Unlock()

	ctx = context.WithoutCancel(ctx)
	byDelay := map[time.Duration][]PendingDelivery{}
	for _, r := range returns {
		byDelay[r.delay] = append(byDelay[r.delay], r.fire)
	}
	var failed []pendingReturn
	for delay, fires := range byDelay {
		settled, err := w.repo.ReturnAlertPending(ctx, fires, delay)
		if err == nil {
			// A message of an alert took in what arrived of its alert meanwhile, and has its own outcome.
			for _, dr := range settled {
				w.svc.outcomes.record(ctx, dr)
			}
			continue
		}
		w.logger.Error(ctx, "failed to put claimed fires back in the queue",
			logging.Field{Key: "count", Value: len(fires)},
			logging.Field{Key: "error", Value: err.Error()})
		for _, r := range returns {
			if r.delay == delay && time.Since(r.since) < returnWindow {
				failed = append(failed, r)
			}
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.returns = append(w.returns, failed...)
	return len(failed) == 0
}

// sweep is the queue's housekeeping: take back fires stranded by a dead worker,
// and collect fires whose trigger can no longer run them.
//
// Both are repairs of conditions measured in minutes, so they run on their own
// slower cadence rather than on every tick. It runs before claiming so anything
// reclaimed can be picked up in the same tick.
func (w *Worker) sweep(ctx context.Context) {
	w.reclaimStale(ctx)
	w.collectOrphaned(ctx)
}

// collectOrphaned drops fires waiting on a trigger that was deleted or switched
// off, recording each so the work is visibly accounted for rather than
// disappearing.
//
// The lifecycle paths drain their own backlog; this catches the fire admitted in
// the instant between a disable committing and that drain running. Nothing else
// ever would: claiming requires an enabled trigger, and the stale-claim reaper
// only touches rows a worker already holds, so such a fire waits forever.
func (w *Worker) collectOrphaned(ctx context.Context) {
	var orphans []OrphanedPending
	var landed []*DeliveryRun
	// One transaction, so a fire is never removed without its outcome.
	err := w.repo.InTransaction(ctx, func(ctx context.Context) error {
		var err error
		if orphans, err = w.repo.DrainOrphanedPending(ctx, w.batch); err != nil {
			return err
		}
		runs := make([]*DeliveryRun, len(orphans))
		for i, o := range orphans {
			runs[i] = orphanOutcome(o)
		}
		landed = w.svc.outcomes.recordAll(ctx, w.repo, runs)
		return nil
	})
	if err != nil {
		w.logger.Error(ctx, "failed to collect orphaned pending deliveries",
			logging.Field{Key: "error", Value: err.Error()})
		return
	}
	for _, dr := range landed {
		w.svc.outcomes.count(ctx, dr)
	}
	if len(orphans) > 0 {
		w.logger.Info(ctx, "dropped fires whose trigger can no longer run them",
			logging.Field{Key: "count", Value: len(orphans)})
	}
}

// reclaimStale takes back fires whose worker died mid-dispatch.
//
// Each one is logged individually and at warning level: a reclaim means a worker
// died holding acknowledged work, which is worth knowing about even though the
// queue recovers by itself.
func (w *Worker) reclaimStale(ctx context.Context) {
	reclaimed, err := w.repo.ReclaimStalePending(ctx, StaleClaimWindow)
	if err != nil {
		w.logger.Error(ctx, "failed to reclaim stale pending deliveries",
			logging.Field{Key: "error", Value: err.Error()})
		return
	}
	for _, id := range reclaimed {
		w.logger.Warn(ctx, "reclaimed a fire whose worker never dispatched it",
			logging.Field{Key: "pending_id", Value: id},
			logging.Field{Key: "stale_after", Value: StaleClaimWindow.String()})
	}
}

// poll sweeps the queue on its slower cadence, then claims a batch of waiting
// fires and hands each to its trigger's lane. It does not wait for them.
func (w *Worker) poll(ctx context.Context) {
	// Sweep on the first tick, then every sweepEvery ticks. The first one
	// matters: a restart is exactly when there are stranded claims to
	// take back, and waiting half a minute to look would be waiting for no
	// reason.
	w.ticks++
	if w.sweepEvery <= 1 || w.ticks%w.sweepEvery == 1 {
		w.sweep(ctx)
	}

	// Before the claim, so that a fire is never put back after it was claimed again.
	if !w.giveBack(ctx) {
		return
	}

	w.mu.Lock()
	limit := min(w.batch, w.maxHeld-w.held)
	w.mu.Unlock()
	if limit <= 0 {
		return
	}
	// A claim that shutdown cuts may have landed, with nobody to put its rows back.
	claimCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), claimTimeout)
	defer cancel()
	claimed, err := w.repo.ClaimPending(claimCtx, limit)
	if err != nil {
		w.logger.Error(ctx, "failed to claim pending deliveries",
			logging.Field{Key: "error", Value: err.Error()})
		return
	}
	byTrigger := map[string][]PendingDelivery{}
	for _, p := range claimed {
		byTrigger[p.TriggerID] = append(byTrigger[p.TriggerID], p)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.held += len(claimed)
	for triggerID, fires := range byTrigger {
		_, busy := w.lanes[triggerID]
		w.lanes[triggerID] = append(w.lanes[triggerID], fires...)
		if !busy {
			w.running.Go(func() { w.runLane(ctx, triggerID) })
		}
	}
}

// runLane dispatches the claimed fires of one trigger until none is left.
//
// Once shutdown is signaled it takes no new one, and the untouched ones go back
// to the queue.
func (w *Worker) runLane(ctx context.Context, triggerID string) {
	for {
		w.mu.Lock()
		fires := w.lanes[triggerID]
		if len(fires) == 0 || ctx.Err() != nil {
			w.held -= len(fires)
			w.returnLocked(fires, 0)
			delete(w.lanes, triggerID)
			w.mu.Unlock()
			return
		}
		// Re-stamp this row AND the rows still waiting behind it, or a row
		// behind slow dispatches would carry a claim old enough for another
		// replica's reaper to take it back and start the same fire a second
		// time. One dispatch is bounded below the stale-claim window, so
		// stamping the whole lane before each one holds all of it inside the
		// window while this worker lives.
		remaining := make([]string, len(fires))
		for i := range fires {
			remaining[i] = fires[i].ID
		}
		w.mu.Unlock()

		// A dispatch that has begun runs to completion on a context detached
		// from shutdown cancellation, the same way ingest detaches its fan-out.
		// Cutting it after StartRun had landed would leave the outcome unwritten
		// and the row still claimed. DispatchPending bounds its own calls, so
		// this cannot hang indefinitely.
		w.dispatch(context.WithoutCancel(ctx), fires[0], remaining)

		w.mu.Lock()
		w.lanes[triggerID] = w.lanes[triggerID][1:]
		w.held--
		w.mu.Unlock()
	}
}

// dispatch runs one claimed fire in the trace of the fire that queued it. The
// poll that claimed it records no span.
//
// A claim that fails to dispatch is still released: leaving it claimed would
// hold a slot no run occupies, silently throttling a healthy trigger.
func (w *Worker) dispatch(ctx context.Context, p PendingDelivery, remaining []string) {
	ctx = observability.ContextWithTraceParent(ctx, p.TraceParent)
	ctx, span := triggersTracer.Start(observability.WithTenant(ctx, p.TenantID), "triggers.Worker.dispatch", trace.WithAttributes(
		observability.TriggerIDKey.String(p.TriggerID),
		observability.TriggerDeliveryIDKey.String(p.DeliveryID),
	))
	defer span.End()
	span.SetAttributes(sourceSpanAttributes(sourcesFromFields(p.Fields))...)

	if err := w.repo.TouchPendingClaims(ctx, remaining); err != nil {
		observability.RecordFailure(span, err, errClaimMaintenance)
		w.logger.Error(ctx, "failed to re-stamp claims before dispatch",
			logging.Field{Key: "pending_id", Value: p.ID},
			logging.Field{Key: "error", Value: err.Error()})
	}
	held, err := w.svc.DispatchPending(ctx, p)
	if err != nil {
		w.mu.Lock()
		w.returnLocked([]PendingDelivery{p}, unreadableTriggerDelay)
		w.mu.Unlock()
		return
	}
	if held {
		// Back in the queue already, waiting for a starting run.
		return
	}
	if err := w.repo.ReleasePending(ctx, p.ID); err != nil {
		observability.RecordFailure(span, err, errClaimMaintenance)
		w.logger.Error(ctx, "failed to release claimed delivery",
			logging.Field{Key: "pending_id", Value: p.ID},
			logging.Field{Key: "error", Value: err.Error()})
	}
}

// RetentionJob purges delivery payloads past each tenant's retention window.
//
// It runs on a timer rather than on write because retention is a promise about
// data at rest: it has to hold for payloads already stored when a tenant
// shortens their window, not only for new ones.
type RetentionJob struct {
	repo        RetentionStore
	logger      logging.Logger
	metrics     *Metrics // nil records nothing
	interval    time.Duration
	defaultDays int
}

// NewRetentionJob constructs the payload purge job. metrics may be nil.
func NewRetentionJob(repo RetentionStore, logger logging.Logger, defaultDays int, metrics *Metrics) *RetentionJob {
	return &RetentionJob{
		repo:        repo,
		logger:      logger,
		metrics:     metrics,
		interval:    time.Hour,
		defaultDays: defaultDays,
	}
}

// Start runs the purge loop until ctx is canceled. It purges once immediately
// so a shortened retention window takes effect on the next deploy rather than
// after the first interval.
//
// Unlike Worker, this deliberately has no Wait: there is nothing to wait for.
// A purge is a pair of DELETEs with no acknowledged work behind them, so a
// shutdown that cuts one short loses nothing — the rows it did not reach are
// still past their window on the next pass, an hour or a restart later.
// Blocking shutdown on an hourly cleanup would trade real availability for a
// tidiness no caller can observe.
func (j *RetentionJob) Start(ctx context.Context) {
	go func() {
		j.purge(ctx)
		ticker := time.NewTicker(j.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				j.purge(ctx)
			}
		}
	}()
}

func (j *RetentionJob) purge(ctx context.Context) {
	// The replay window is a window, not a ledger. Pruned here rather than on a
	// job of its own: it is the same kind of promise (data the platform holds
	// about inbound deliveries has a lifetime), on the same cadence, and a
	// second timer for one DELETE would be ceremony.
	if _, err := j.repo.PruneReplayKeys(ctx, replayWindow); err != nil {
		j.logger.Error(ctx, "replay-key prune failed",
			logging.Field{Key: "error", Value: err.Error()})
	}

	// A message that waits is said again after its window, so older rows say nothing.
	if _, err := j.repo.PruneMessages(ctx, 24*messageWindow); err != nil {
		j.logger.Error(ctx, "forgetting old messages failed",
			logging.Field{Key: "error", Value: err.Error()})
	}

	if _, err := j.repo.PurgeTickets(ctx, j.defaultDays); err != nil {
		j.logger.Error(ctx, "forgetting tickets past retention failed",
			logging.Field{Key: "error", Value: err.Error()})
	}

	n, err := j.repo.PurgePayloads(ctx, j.defaultDays)
	if err != nil {
		// Loud: a retention promise that has silently stopped running is worse
		// than not having made it.
		j.logger.Error(ctx, "payload retention purge failed",
			logging.Field{Key: "error", Value: err.Error()})
		return
	}
	// Record the success, not only the rows. A rows counter sits at zero both
	// when there is nothing to purge and when the job has died; only the
	// timestamp tells those apart, and it is the one an alert should watch.
	j.metrics.recordPurge(ctx, n, time.Now())
	if n > 0 {
		j.logger.Info(ctx, "purged delivery payloads past retention",
			logging.Field{Key: "rows", Value: n})
	}
}
