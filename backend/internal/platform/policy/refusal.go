package policy

import (
	"context"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	// refusalMaxAge is how long ago a bundle may have been confirmed and still refuse.
	refusalMaxAge = time.Second
	// refusalRefreshTimeout is how long a refusal waits for the policy service.
	refusalRefreshTimeout = 2 * time.Second
)

// RefusalRefresh is the rule of an enforcement point that is about to refuse on
// a cached policy bundle: the policy service must have confirmed the bundle
// within the last second, unless it does not answer. One tenant is asked at most
// once a second, failed tries included, and requests waiting at the same time
// share one try. The zero value is ready to use.
type RefusalRefresh struct {
	flights singleflight.Group
	mu      sync.Mutex
	failed  map[string]time.Time
}

// Run loads the tenant's bundle unless confirmedAt says the copy is recent.
// confirmedAt returns the zero time when there is no copy. load is given 2
// seconds, and goes on when ctx ends because other requests wait for it. Run
// returns when the try ends or ctx does: the caller then decides again on
// whatever copy it holds.
func (r *RefusalRefresh) Run(ctx context.Context, tenantID string, confirmedAt func() time.Time, load func(context.Context) error) {
	if time.Since(confirmedAt()) <= refusalMaxAge {
		return
	}
	done := r.flights.DoChan(tenantID, func() (any, error) {
		// Another try may have ended since the caller looked.
		if time.Since(confirmedAt()) <= refusalMaxAge || r.failedRecently(tenantID) {
			return nil, nil
		}
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refusalRefreshTimeout)
		defer cancel()
		if err := load(loadCtx); err != nil {
			r.fail(tenantID)
		}
		return nil, nil
	})
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (r *RefusalRefresh) failedRecently(tenantID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return time.Since(r.failed[tenantID]) <= refusalMaxAge
}

func (r *RefusalRefresh) fail(tenantID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failed == nil {
		r.failed = make(map[string]time.Time)
	}
	r.failed[tenantID] = time.Now()
}
