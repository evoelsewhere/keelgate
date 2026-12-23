package dockerruntime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// prefetchTimeout bounds one background pull. A sandbox image can be several gigabytes.
const prefetchTimeout = 30 * time.Minute

// pull is one background pull.
type pull struct {
	done chan struct{} // closed when the pull ends
	// wanted is closed when a sandbox waits for the image. The pull then does not wait for the ones ahead of it.
	wanted chan struct{}
	want   sync.Once
	// then are called with how the pull ended. The driver's mutex guards them.
	then []func(context.Context, error)
}

// PrefetchImage pulls ref in the background, so a sandbox starts from an image the host already holds. auths are the
// registry credentials to try in order, as EnsureImage takes them. They are used for this pull and not kept: a sandbox
// that starts later sends none. A ref whose pull waits or runs is not pulled twice. Pulls run one at a time, so a host
// that starts with many images missing keeps its network and disk for the agents.
func (d *Driver) PrefetchImage(ctx context.Context, ref string, auths []string) {
	d.PrefetchImageThen(ctx, ref, auths, nil)
}

// PrefetchImageThen is PrefetchImage with a call of then when the pull ends, also for a pull that already waits or
// runs. then may be nil.
func (d *Driver) PrefetchImageThen(ctx context.Context, ref string, auths []string, then func(context.Context, error)) {
	d.mu.Lock()
	if running := d.pulls[ref]; running != nil {
		if then != nil {
			running.then = append(running.then, then)
		}
		d.mu.Unlock()
		return
	}
	p := &pull{done: make(chan struct{}), wanted: make(chan struct{})}
	if then != nil {
		p.then = []func(context.Context, error){then}
	}
	d.pulls[ref] = p
	d.mu.Unlock()

	// The pull outlives the request that asked for it.
	ctx = storage.Detach(ctx)
	go func() { // not in bg: a shutdown does not wait for a pull
		select {
		case d.pullSlot <- struct{}{}:
			defer func() { <-d.pullSlot }()
		case <-p.wanted:
		}
		pullCtx, cancel := context.WithTimeout(ctx, prefetchTimeout)
		defer cancel()
		err := d.engine.EnsureImage(pullCtx, ref, auths...)
		d.mu.Lock()
		delete(d.pulls, ref)
		ended := p.then
		d.mu.Unlock()
		close(p.done)
		for _, f := range ended {
			f(ctx, err)
		}
		if err != nil {
			d.logger.Error(ctx, "sandbox image pull failed",
				logging.Field{Key: "image", Value: ref}, logging.Field{Key: "error", Value: err.Error()})
			return
		}
		d.logger.Info(ctx, "sandbox image is on the host", logging.Field{Key: "image", Value: ref})
	}()
}

// ImageOnHost reports whether the engine holds ref. An engine that cannot tell reports false.
func (d *Driver) ImageOnHost(ctx context.Context, ref string) (bool, error) {
	ids, ok := d.engine.(ImageIdentifier)
	if !ok {
		return false, nil
	}
	_, err := ids.ImageID(ctx, ref)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look for image %s: %w", ref, err)
	}
	return true, nil
}

// waitPull waits for a background pull of ref, which starts now if it was waiting for others. The caller then ensures the image itself, which costs one
// inspect when the pull succeeded.
func (d *Driver) waitPull(ctx context.Context, ref string) error {
	d.mu.Lock()
	p := d.pulls[ref]
	d.mu.Unlock()
	if p == nil {
		return nil
	}
	p.want.Do(func() { close(p.wanted) })
	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for the pull of %s: %w", ref, ctx.Err())
	}
}

// ensureVolume creates the volume, limited to size bytes when the engine can limit one. Docker Engine can when its data
// directory is on XFS or ext4 with project quotas. On any other engine the volume has no limit, which is logged once.
func (d *Driver) ensureVolume(ctx context.Context, name string, labels map[string]string, size int64) error {
	if size <= 0 || d.noQuota.Load() {
		return d.engine.EnsureVolume(ctx, name, labels, 0)
	}
	limited := d.engine.EnsureVolume(ctx, name, labels, size)
	if limited == nil {
		d.quota.Store(true)
		return nil
	}
	if err := d.engine.EnsureVolume(ctx, name, labels, 0); err != nil {
		return err
	}
	if !d.noQuota.Swap(true) {
		d.logger.Warn(ctx, "the engine cannot limit the size of a volume; sandbox disk sizes are not enforced on this host",
			logging.Field{Key: "error", Value: limited.Error()})
	}
	return nil
}
