package apply

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// WatchOptions configure Watch.
type WatchOptions struct {
	// Poll is how often the directory is hashed to find a change. A bind mount
	// on Docker Desktop or WSL2 delivers no file events, so the watch polls.
	Poll time.Duration
	// Resync reconciles again after this long without a change, so a service that
	// restarted, a missed event or an item that was not live yet converges.
	Resync time.Duration
	// Secrets supplies the Secrets no manifest declares.
	Secrets manifest.SecretStore
	// SecretsDir is watched with the directory, when a store reads from it.
	SecretsDir string
}

// Watch reconciles dir, then reconciles it again when a file changes and every
// Resync. A directory that fails to load keeps the last good state in the
// services: nothing is applied, nothing is pruned, and the error is logged
// until the directory is fixed. It returns when ctx ends.
func (r *Reconciler) Watch(ctx context.Context, dir string, opts WatchOptions) error {
	if opts.Poll <= 0 {
		opts.Poll = 2 * time.Second
	}
	if opts.Resync <= 0 {
		opts.Resync = 5 * time.Minute
	}
	var last string
	lastRun := time.Time{}
	tick := time.NewTicker(opts.Poll)
	defer tick.Stop()
	for {
		sum, err := fingerprint(dir, opts.SecretsDir)
		switch {
		case err != nil:
			r.opts.Logger.Warn(ctx, "cannot read the configuration directory", logging.Field{Key: "error", Value: err.Error()})
		case sum != last || time.Since(lastRun) >= opts.Resync:
			last, lastRun = sum, time.Now()
			r.reconcileDir(ctx, dir, opts.Secrets)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// ReconcileDir loads dir and applies it once. A load error returns before
// anything is applied.
func (r *Reconciler) ReconcileDir(ctx context.Context, dir string, secrets manifest.SecretStore) (*Report, error) {
	set, err := manifest.LoadDir(dir, secrets)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", dir, err)
	}
	return r.Run(ctx, set)
}

func (r *Reconciler) reconcileDir(ctx context.Context, dir string, secrets manifest.SecretStore) {
	rep, err := r.ReconcileDir(ctx, dir, secrets)
	if err != nil {
		r.opts.Logger.Error(ctx, "configuration not applied", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	level := r.opts.Logger.Info
	if !rep.OK() {
		level = r.opts.Logger.Warn
	}
	level(ctx, "configuration reconciled",
		logging.Field{Key: "summary", Value: strings.ReplaceAll(rep.Summary(), "\n", "; ")})
}

// fingerprint hashes the names, sizes and modification times of the files
// under the directories, which is enough to see a change without reading them.
func fingerprint(dirs ...string) (string, error) {
	h := sha256.New()
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if path != dir && strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			info, infoErr := os.Stat(path)
			if infoErr != nil {
				return infoErr
			}
			fmt.Fprintf(h, "%s\x00%d\x00%d\n", path, info.Size(), info.ModTime().UnixNano())
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
