package triggers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel/trace"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	inferenceclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// A queued fire that meets a fault of the platform waits and is tried again, for
// up to a day after it arrived: a restart of keelgate-agents must not cost the
// fires that were due in that minute.
const (
	maxQueueWait  = 24 * time.Hour
	minRetryDelay = 10 * time.Second
	maxRetryDelay = 10 * time.Minute
	// waitingReasonPrefix starts every reason a waiting delivery carries.
	waitingReasonPrefix = "waiting "
)

// startAgainError marks a fault after which the same fire may be dispatched
// again: nothing it asked for can happen twice.
type startAgainError struct{ err error }

func (e *startAgainError) Error() string { return e.err.Error() }
func (e *startAgainError) Unwrap() error { return e.err }

// mayWait reports whether a fire that failed with err is tried again later. A
// trigger that refuses rather than queues answers at once.
func mayWait(t Trigger, p PendingDelivery, err error) bool {
	return t.Overflow != OverflowRefuse && fresh(p) && passingFault(err)
}

// fresh reports whether a fire was queued recently enough to be tried again.
func fresh(p PendingDelivery) bool { return time.Since(p.EnqueuedAt) < maxQueueWait }

// passingFault reports whether err is a fault of the platform that passes by
// itself, and says nothing about the trigger or the fire.
func passingFault(err error) bool {
	if errors.Is(err, httpclient.ErrBuildRequest) {
		return false
	}
	for _, target := range []error{
		agentsclient.ErrUpstreamUnavailable, inferenceclient.ErrUpstreamUnavailable, inferenceclient.ErrRateLimited,
		identityclient.ErrUnexpectedStatus, context.DeadlineExceeded, io.ErrUnexpectedEOF,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		// Connection lost, resources short, server stopping, transaction rolled back.
		return slices.ContainsFunc([]string{"08", "53", "57", "40"}, func(class string) bool { return strings.HasPrefix(pgErr.Code, class) })
	}
	_, network := errors.AsType[net.Error](err)
	_, connect := errors.AsType[*pgconn.ConnectError](err)
	return network || connect || pgconn.SafeToRetry(err)
}

// neverSent reports whether a request failed before a connection stood, so that
// the other side did not see it. A message to a run has no key that would stop a
// second copy.
func neverSent(err error) bool {
	op, ok := errors.AsType[*net.OpError](err)
	return ok && op.Op == "dial"
}

// waitToStart puts a fire back in the queue to be tried again, and says on its
// delivery why it waits. The wait grows with the age of the fire. A returned
// error leaves putting it back to the worker.
func (s *Service) waitToStart(ctx context.Context, t Trigger, p PendingDelivery, cause error) error {
	return s.waitAtLeast(ctx, t, p, cause, 0)
}

// waitAtLeast is waitToStart for a fault that says how long to wait.
func (s *Service) waitAtLeast(ctx context.Context, t Trigger, p PendingDelivery, cause error, atLeast time.Duration) error {
	observability.RecordFailure(trace.SpanFromContext(ctx), cause, errDispatchFailed)
	delay := min(max(time.Since(p.EnqueuedAt)/2, minRetryDelay, atLeast), max(maxRetryDelay, min(atLeast, time.Hour)))
	s.logger.Warn(ctx, "pending dispatch met a platform fault; the fire waits",
		logging.Field{Key: "trigger_id", Value: t.ID},
		logging.Field{Key: "delivery_id", Value: p.DeliveryID},
		logging.Field{Key: "delay", Value: delay.String()},
		logging.Field{Key: "error", Value: cause.Error()},
	)
	// The console shows what follows the last ": " of a reason, which must be all of this one.
	text := strings.ReplaceAll(truncateBytes(cleanText(cause.Error()), maxDecisionErrorBytes), ": ", ", ")
	reason := waitingReasonPrefix + "to be tried again after a platform fault (" + text + ")"
	settled, err := s.repo.RetryAlertPending(ctx, p, delay, reason)
	if err != nil {
		return fmt.Errorf("return the fire to the queue: %w", err)
	}
	if settled != nil {
		// A message of an alert took in what arrived of its alert while it was being dispatched, and has its own outcome.
		s.outcomes.record(ctx, settled)
	}
	return nil
}
