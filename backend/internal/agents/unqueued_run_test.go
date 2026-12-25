package agents

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

var errDatabaseAway = errors.New("connection refused")

// awayRepo and awayQueue fail what StartRun writes after the run row while away is set, as a database that restarts
// at that moment does.
type awayRepo struct {
	RunRepository
	away *bool
}

func (r awayRepo) MarkRunFailed(ctx context.Context, id string) error {
	if *r.away {
		return errDatabaseAway
	}
	return r.RunRepository.MarkRunFailed(ctx, id)
}

func (r awayRepo) ReleaseRunDelivery(ctx context.Context, id string) error {
	if *r.away {
		return errDatabaseAway
	}
	return r.RunRepository.ReleaseRunDelivery(ctx, id)
}

type awayQueue struct {
	runQueue
	away *bool
}

func (q awayQueue) QueueRun(ctx context.Context, id string, at time.Time) error {
	if *q.away {
		return errDatabaseAway
	}
	return q.runQueue.QueueRun(ctx, id, at)
}

// Nothing starts a run that was stored and never queued. The trigger asks again for the same delivery, and the answer
// must be a run that starts.
func TestStartRun_RetryAfterAnOutageStartsARunThatIsQueued(t *testing.T) {
	f, repo, _, _ := newTestService(t)
	at := seedAutonomousAgentType(t, repo, "at-1", "t1", "reviewer")
	ctx := withPrincipalCtx(context.Background(), "t1", token.PrincipalTypeService, "trigger:trig-1")
	away := true
	f.run.repo, f.run.queue = awayRepo{RunRepository: f.run.repo, away: &away}, awayQueue{runQueue: f.run.queue, away: &away}
	if _, err := f.run.StartRun(ctx, dedupReq(at.ID)); !errors.Is(err, errDatabaseAway) {
		t.Fatalf("first StartRun = %v, want the outage", err)
	}
	away = false

	run, err := f.run.StartRun(ctx, dedupReq(at.ID))
	if err != nil {
		t.Fatalf("StartRun after the outage: %v", err)
	}
	if len(repo.queued) != 1 || repo.queued[0] != run.ID {
		t.Errorf("queued = %v and the answer is run %s (state %s), want that run queued", repo.queued, run.ID, run.State)
	}
	if len(repo.runs) != 2 {
		t.Fatalf("runs = %d, want the one that was cut short and the new one", len(repo.runs))
	}
	for id, r := range repo.runs {
		if id != run.ID && r.State != RunStateFailed {
			t.Errorf("the run that was cut short is %s, want failed", r.State)
		}
	}
}
