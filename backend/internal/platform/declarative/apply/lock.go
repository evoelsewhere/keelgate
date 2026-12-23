package apply

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// LockFile is the file of the output directory a run holds locked, so that
// `keelgate apply` and config-sync never write the registry at the same time.
const LockFile = ".lock"

const (
	lockPoll = 100 * time.Millisecond
	lockSlow = 10 * time.Second
)

// lock takes the exclusive lock of the output directory and returns its
// release. It waits for the run that holds it until ctx ends.
func (r *Reconciler) lock(ctx context.Context) (func(), error) {
	dir := r.opts.OutDir
	if dir == "" {
		return func() {}, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec G301 -- the services read the directory as other users
		return nil, fmt.Errorf("create %s: %w", dir, err)
	}
	path := filepath.Join(dir, LockFile)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) // #nosec G304 -- a fixed name in the configured directory
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	since, warned := time.Now(), false
	for {
		release, held, err := tryLock(f)
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("lock %s: %w", path, err)
		}
		if held {
			return func() { release(); _ = f.Close() }, nil
		}
		if !warned && time.Since(since) > lockSlow {
			warned = true
			r.opts.Logger.Warn(ctx, "waiting for another run to finish writing the registry", logging.Field{Key: "file", Value: path})
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, fmt.Errorf("lock %s: %w", path, ctx.Err())
		case <-time.After(lockPoll):
		}
	}
}
