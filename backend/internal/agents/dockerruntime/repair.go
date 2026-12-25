package dockerruntime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

const (
	// volumeGrace is how long a managed volume stays after the sweep first saw no container mount it. A launch
	// creates its volume before its container, and takes far less than this.
	volumeGrace = 30 * time.Minute
	// volumeSweepInterval is how often at most the sweep lists the volumes: Repair runs far more often.
	volumeSweepInterval = 5 * time.Minute
	// volumeSweepTimeout bounds one sweep: launches wait for it.
	volumeSweepTimeout = time.Minute
)

// errRemovalRunning reports an instance whose removal another call of this process works on.
var errRemovalRunning = errors.New("the instance is already being removed")

// removal is the removal of one instance that this process decided on. It is kept after a failure, so the retry gives the
// instance the same grace.
type removal struct {
	grace   time.Duration
	running bool
}

// startRemoval marks the instance as being removed with grace. It reports false when a removal of it already runs.
func (d *Driver) startRemoval(id string, grace time.Duration) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.removals[id].running {
		return false
	}
	d.removals[id] = removal{grace: grace, running: true}
	return true
}

// endRemoval forgets a removal that succeeded and leaves a failed one for the next Repair.
func (d *Driver) endRemoval(id string, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err == nil {
		delete(d.removals, id)
		return
	}
	r := d.removals[id]
	r.running = false
	d.removals[id] = r
}

// shortenDrain stops an instance whose removal runs with a longer grace, such as the drain of an agent that is then
// deleted. The running removal still removes it.
func (d *Driver) shortenDrain(ctx context.Context, id string, grace time.Duration) {
	d.mu.Lock()
	r := d.removals[id]
	shorter := r.running && grace < r.grace
	if shorter {
		r.grace = grace
		d.removals[id] = r
	}
	d.mu.Unlock()
	if !shorter {
		return
	}
	d.markDraining(ctx, id, grace)
	ctx = storage.Detach(ctx)
	d.bg.Go(func() {
		if err := d.engine.StopContainer(ctx, id, grace); err != nil && !errors.Is(err, ErrNotFound) {
			d.logger.Warn(ctx, "shorten the drain of an instance failed", fieldInstance(id), logging.Field{Key: "error", Value: err.Error()})
		}
	})
}

// graceLeft is what remains of the grace of a draining instance whose removal an earlier process decided. It is at least
// the delete grace, so that an instance whose time is over can still end its runs in order.
func (d *Driver) graceLeft(r Record) time.Duration {
	return max(r.DrainUntil.Sub(d.now()), d.cfg.DeleteGrace)
}

// Repair finishes what an engine that failed for a while left undone. It removes every draining instance that no removal
// works on, attaches the control containers a tenant network misses, such as a recreated proxy, and removes leftover
// volumes. It also reads what the sandboxes use. The scaler calls it on each pass.
func (d *Driver) Repair(ctx context.Context) error {
	return errors.Join(d.retryRemovals(ctx), d.attachMissing(ctx), d.sweepServices(ctx, ""), d.sweepVolumes(ctx), d.SampleUsage(ctx))
}

// retryRemovals starts the removal of every draining instance that no removal works on, and of every creation this
// process gave up and could not remove.
func (d *Driver) retryRemovals(ctx context.Context) error {
	recs, err := d.reg.ListAll(ctx)
	if err != nil {
		return fmt.Errorf("list instances: %w", err)
	}
	for _, r := range recs {
		d.mu.Lock()
		last, decided := d.removals[r.ID]
		d.mu.Unlock()
		// A creation that failed while the registry was away could not be marked draining. Its row would count toward the
		// pool for ever.
		if last.running || r.State != StateDraining && (r.State != StateCreating || !decided) {
			continue
		}
		// A removal that ended since the listing deleted the row.
		if now, getErr := d.reg.Get(ctx, r.ID); getErr != nil || now.State != r.State {
			continue
		}
		grace := d.graceLeft(r)
		if decided {
			grace = last.grace
		}
		d.removeAsync(ctx, r, grace)
	}
	return nil
}

// attachMissing attaches each control container to the tenant networks it is not on. It takes one inspect per control
// container, whatever the number of tenants. A control container that does not exist is logged and left out.
func (d *Driver) attachMissing(ctx context.Context) error {
	// Held so no network is attached while RemoveTenant detaches it.
	d.netMu.Lock()
	defer d.netMu.Unlock()
	nets, err := d.engine.ListNetworks(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		return fmt.Errorf("list tenant networks: %w", err)
	}
	nets = slices.DeleteFunc(nets, func(n Network) bool {
		tenant := n.Labels[LabelTenant]
		return tenant == "" || n.Name != d.NetworkName(tenant)
	})
	if len(nets) == 0 {
		return nil
	}
	slices.SortFunc(nets, func(a, b Network) int { return strings.Compare(a.Name, b.Name) })
	var errs []error
	for _, a := range d.cfg.Control {
		if a.Container == "" {
			continue
		}
		info, err := d.engine.InspectContainer(ctx, a.Container)
		if errors.Is(err, ErrNotFound) {
			d.logger.Warn(ctx, "a control container is missing; the tenant networks cannot attach it",
				logging.Field{Key: "container", Value: a.Container})
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("inspect %s: %w", a.Container, err))
			continue
		}
		for _, n := range nets {
			if _, attached := info.Addrs[n.Name]; attached {
				continue
			}
			if err := d.attach(ctx, n, a); err != nil {
				errs = append(errs, err)
				continue
			}
			d.logger.Info(ctx, "attached a control container to a tenant network",
				logging.Field{Key: "container", Value: a.Container}, logging.Field{Key: "network", Value: n.Name})
		}
	}
	return errors.Join(errs...)
}

// sweepVolumes removes the managed volumes that no container has mounted for volumeGrace: one the engine refused to
// remove with its container, or one whose container was gone before its name was read. Reconcile does it at once at
// the start. It removes nothing when a listing fails.
//
// A launch creates its volume before its container, and a sandbox takes up its run's volume name again, so a volume
// unused for long can be about to be mounted. No sweep runs while a launch does, and launches wait for a sweep.
func (d *Driver) sweepVolumes(ctx context.Context) error {
	lister, ok := d.engine.(VolumeLister)
	// With a launch running the sweep stays due, and the next pass tries again.
	if !ok || !d.volumeUse.TryLock() {
		return nil
	}
	defer d.volumeUse.Unlock()
	if !d.volumeSweepDue() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, volumeSweepTimeout)
	defer cancel()
	managed := map[string]string{LabelManaged: "true"}
	vols, err := lister.ListVolumes(ctx, managed)
	if err != nil {
		return fmt.Errorf("list volumes: %w", err)
	}
	// After the volumes, so that a container created between the two listings counts. A stopped one does too.
	infos, err := d.engine.ListContainers(ctx, managed)
	if err != nil {
		return fmt.Errorf("list containers for the volume sweep: %w", err)
	}
	for _, v := range d.unusedTooLong(vols, mountedVolumes(infos)) {
		d.dropVolume(ctx, v)
	}
	// Tool volumes carry no managed label, so the containers above, which do, are all that can mount one.
	return d.sweepToolVolumes(ctx, lister, infos)
}

func (d *Driver) volumeSweepDue() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	if now.Sub(d.volumesListed) < volumeSweepInterval {
		return false
	}
	d.volumesListed = now
	return true
}

// unusedTooLong returns the volumes of vols that no container has mounted for volumeGrace. A volume that is mounted
// or gone is forgotten.
func (d *Driver) unusedTooLong(vols []string, mounted map[string]bool) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	since := make(map[string]time.Time, len(vols))
	var expired []string
	for _, v := range vols {
		if mounted[v] {
			continue
		}
		first, seen := d.unusedSince[v]
		if !seen {
			first = now
		}
		since[v] = first
		if now.Sub(first) >= volumeGrace {
			expired = append(expired, v)
		}
	}
	d.unusedSince = since
	return expired
}
