package apply

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sigs.k8s.io/yaml"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// consoleInput is what a console run knows beside its set.
type consoleInput struct {
	resources []declarative.ConsoleResource
	// problems are the resources of active tenants that are not in the set. Their sources and links stay.
	problems []manifest.ConsoleProblem
}

// Sync projects the resources created in the console, for the active tenants of
// the tenant registry in OutDir. It needs Options.Origin console and a Box.
func (r *Reconciler) Sync(ctx context.Context, resources []declarative.ConsoleResource) (*Report, error) {
	if r.opts.Origin != declarative.OriginConsole || r.opts.Box == nil || r.opts.OutDir == "" {
		return nil, errors.New("sync needs the console origin, the secrets key and an output directory")
	}
	unlock, err := r.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	// Read under the lock, so that a run of `keelgate apply` cannot change the tenants between the two.
	tenants, err := readTenants(r.opts.OutDir)
	if err != nil {
		return nil, err
	}
	set, problems := manifest.FromConsole(tenants, resources, r.opts.Box)
	return r.run(ctx, set, consoleInput{resources: resources, problems: problems})
}

// readTenants reads the tenant registry. A directory without one has no tenants.
func readTenants(dir string) ([]declarative.RegistryEntry, error) {
	data, err := os.ReadFile(filepath.Join(dir, RegistryFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var file declarative.RegistryFile
	if err == nil {
		err = yaml.Unmarshal(data, &file)
	}
	if err != nil {
		return nil, fmt.Errorf("read the tenant registry: %w", err)
	}
	return file.Tenants, nil
}

// keepConsoleLinks lists, for each active tenant, every integration the console
// holds, one that cannot be projected now included: its links stay.
func (rn *run) keepConsoleLinks() map[string][]IntegrationRef {
	keep := map[string][]IntegrationRef{}
	for _, t := range rn.set.Tenants() {
		keep[t.Name] = []IntegrationRef{}
	}
	for _, res := range rn.in.resources {
		if _, ok := keep[res.TenantID]; ok && res.Kind == v1.KindIntegration {
			keep[res.TenantID] = append(keep[res.TenantID], IntegrationRef{Name: res.Name, UID: declarative.ConsoleUID(res.ID)})
		}
	}
	return keep
}

// consolePruneTenants lists the tenants a console run looks for sources in: the
// active ones, and those that still have a resource or an entry to withdraw.
func (rn *run) consolePruneTenants() map[string]bool {
	tenants := map[string]bool{}
	for _, t := range rn.set.Tenants() {
		tenants[t.Name] = true
	}
	for _, res := range rn.in.resources {
		tenants[res.TenantID] = true
	}
	for id := range rn.files.ownTenants {
		tenants[id] = true
	}
	delete(tenants, "")
	return tenants
}

// SyncOptions configure WatchConsole.
type SyncOptions struct {
	// Poll is how often Fetch is asked for a change.
	Poll time.Duration
	// Resync projects again after this long without a change.
	Resync time.Duration
	// Retry projects again after this long when a run did not end well.
	Retry time.Duration
	// Fetch returns the console resources. It answers Unchanged while version is current.
	Fetch func(ctx context.Context, version string) (declarative.ConsoleResources, error)
}

// fetchFailureLogEvery limits the log while the resources cannot be read.
const fetchFailureLogEvery = time.Minute

// consoleWatch is the state of one WatchConsole.
type consoleWatch struct {
	r    *Reconciler
	opts SyncOptions

	// version and resources are those of the last answer that had resources. have says there was one.
	version   string
	resources []declarative.ConsoleResource
	have      bool
	// changed is set by an answer of another version and cleared by the run for it.
	changed bool
	// tenants, lastRun and ok describe the last run.
	tenants             string
	lastRun, lastLogged time.Time
	ok                  bool
}

// WatchConsole runs Sync when the console resources or the tenants change, and
// every Resync. Nothing is written while the resources cannot be read. It
// returns when ctx ends.
func (r *Reconciler) WatchConsole(ctx context.Context, opts SyncOptions) error {
	if opts.Poll <= 0 {
		opts.Poll = 2 * time.Second
	}
	if opts.Resync <= 0 {
		opts.Resync = 5 * time.Minute
	}
	if opts.Retry <= 0 {
		opts.Retry = 10 * time.Second
	}
	w := &consoleWatch{r: r, opts: opts}
	tick := time.NewTicker(opts.Poll)
	defer tick.Stop()
	for {
		if w.fetch(ctx) && w.have {
			w.syncWhenDue(ctx)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// fetch asks for the console resources and reports whether it got an answer.
func (w *consoleWatch) fetch(ctx context.Context) bool {
	answer, err := w.opts.Fetch(ctx, w.version)
	if err != nil {
		if ctx.Err() == nil && time.Since(w.lastLogged) >= fetchFailureLogEvery {
			w.lastLogged = time.Now()
			w.r.opts.Logger.Warn(ctx, "cannot read the console resources", logging.Field{Key: "error", Value: err.Error()})
		}
		return false
	}
	if !answer.Unchanged {
		w.changed = w.changed || !w.have || answer.Version != w.version
		w.version, w.resources, w.have, w.lastLogged = answer.Version, answer.Resources, true, time.Time{}
	}
	return true
}

// syncWhenDue runs Sync after a change, after Resync, and after Retry when the last run did not end well.
func (w *consoleWatch) syncWhenDue(ctx context.Context) {
	tenants, err := tenantsSum(w.r.opts.OutDir)
	if err != nil {
		w.r.opts.Logger.Warn(ctx, "cannot read the tenant registry", logging.Field{Key: "error", Value: err.Error()})
		return
	}
	age := time.Since(w.lastRun)
	if !w.changed && tenants == w.tenants && age < w.opts.Resync && (w.ok || age < w.opts.Retry) {
		return
	}
	w.changed, w.tenants, w.lastRun = false, tenants, time.Now()
	w.ok = w.r.syncOnce(ctx, w.resources)
}

// syncOnce runs Sync, logs what it did and reports whether all went well.
func (r *Reconciler) syncOnce(ctx context.Context, resources []declarative.ConsoleResource) bool {
	rep, err := r.Sync(ctx, resources)
	if err != nil {
		r.opts.Logger.Error(ctx, "console resources not projected", logging.Field{Key: "error", Value: err.Error()})
		return false
	}
	level := r.opts.Logger.Info
	if !rep.OK() {
		level = r.opts.Logger.Warn
	}
	level(ctx, "console resources projected", logging.Field{Key: "summary", Value: strings.ReplaceAll(rep.Summary(), "\n", "; ")})
	return rep.OK()
}

// tenantsSum hashes the tenant registry, so that a change of it is seen.
func tenantsSum(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, RegistryFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}
