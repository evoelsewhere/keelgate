package dockerruntime

import (
	"context"
	"fmt"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// PlatformReserve is the memory an automatic budget leaves to the platform's own services.
const PlatformReserve = int64(2) << 30

// FiguresInterval is how often the driver reads the engine's figures again.
const FiguresInterval = time.Minute

// quotaProbeSize is the size of the volume that shows whether the engine can limit one.
const quotaProbeSize = 1 << 20

// DiskLimit says whether the engine can limit the size of a volume.
type DiskLimit string

// The answers to whether the engine limits a volume.
const (
	DiskLimitEnforced    DiskLimit = "enforced"
	DiskLimitNotEnforced DiskLimit = "not_enforced"
	DiskLimitUnknown     DiskLimit = "unknown"
)

// Figures are what the engine has and what the runtime holds of it, as last read.
type Figures struct {
	// CPUs and MemoryBytes are the engine's. Zero means they were not read or not reported.
	CPUs        int
	MemoryBytes int64
	// Budget is the host memory budget in bytes. Zero means there is none.
	Budget int64
	// Used is the sum of the hard limits of the containers that agents and sandboxes hold. The pool's instances that no
	// agent has yet are not among them: a new run binds one, and the runtime removes the others when it needs the room.
	Used      int64
	DiskLimit DiskLimit
}

// AutoBudget is the host memory budget of an engine with total bytes of memory: the total less PlatformReserve, and at
// least half of the total, in whole MiB. It is zero when the engine reports no memory.
func AutoBudget(total int64) int64 {
	if total <= 0 {
		return 0
	}
	return max(total-PlatformReserve, total/2) >> 20 << 20
}

// budget is the host memory budget in force, zero without one.
func (d *Driver) budget() int64 {
	if !d.cfg.AutoHostMemoryBudget {
		return d.cfg.HostMemoryBudget
	}
	return AutoBudget(d.engineMemory.Load())
}

// Figures returns the last figures read. It never calls the engine.
func (d *Driver) Figures() Figures {
	f := Figures{
		CPUs: int(d.engineCPUs.Load()), MemoryBytes: d.engineMemory.Load(), Budget: d.budget(), Used: d.used.Load(),
		DiskLimit: DiskLimitUnknown,
	}
	switch {
	case d.noQuota.Load():
		f.DiskLimit = DiskLimitNotEnforced
	case d.quota.Load():
		f.DiskLimit = DiskLimitEnforced
	}
	return f
}

// noteEngine keeps the engine's CPUs and memory. A figure the engine does not report keeps the last one.
func (d *Driver) noteEngine(info EngineInfo) {
	if info.NCPU > 0 {
		d.engineCPUs.Store(int64(info.NCPU))
	}
	if info.MemTotal > 0 {
		d.engineMemory.Store(info.MemTotal)
	}
}

// RefreshFigures reads the engine's figures and the memory in use, and finds out once whether the engine limits a volume.
func (d *Driver) RefreshFigures(ctx context.Context) error {
	info, err := d.engine.Info(ctx)
	if err != nil {
		return fmt.Errorf("read the engine's figures: %w", err)
	}
	d.noteEngine(info)
	d.probeQuota(ctx)
	return d.noteUsed(ctx)
}

// noteUsed reads what Figures.Used reports.
func (d *Driver) noteUsed(ctx context.Context) error {
	// The rows are read first, so an instance that leaves the pool in between counts as spare and not as missing.
	recs, err := d.reg.ListAll(ctx)
	if err != nil {
		return fmt.Errorf("list instances for the memory in use: %w", err)
	}
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		return fmt.Errorf("list containers for the memory in use: %w", err)
	}
	held, used := heldMemory(infos)
	for _, r := range recs {
		if inPool(r) {
			used -= held[r.ID]
		}
	}
	d.used.Store(used)
	return nil
}

// probeQuota creates a small limited volume and removes it, which tells whether the engine limits one without a sandbox.
// An engine that creates the volume only without a size cannot limit it. Any other failure leaves the answer open.
func (d *Driver) probeQuota(ctx context.Context) {
	if d.quota.Load() || d.noQuota.Load() {
		return
	}
	name := d.cfg.NetworkPrefix + "quota-probe"
	labels := map[string]string{LabelManaged: "true"}
	// A volume left by a stopped process would be returned as it is, whatever size is asked.
	d.dropVolume(ctx, name)
	limited := d.engine.EnsureVolume(ctx, name, labels, quotaProbeSize)
	if limited == nil {
		d.quota.Store(true)
		d.dropVolume(ctx, name)
		return
	}
	if err := d.engine.EnsureVolume(ctx, name, labels, 0); err != nil {
		return
	}
	d.dropVolume(ctx, name)
	if !d.noQuota.Swap(true) {
		d.logger.Warn(ctx, "the engine cannot limit the size of a volume; sandbox disk sizes are not enforced on this host",
			logging.Field{Key: "error", Value: limited.Error()})
	}
}

// FollowFigures reads the figures again every FiguresInterval until ctx ends. A failed read keeps the last figures.
func (d *Driver) FollowFigures(ctx context.Context) {
	d.bg.Go(func() {
		tick := time.NewTicker(FiguresInterval)
		defer tick.Stop()
		for {
			if err := d.RefreshFigures(ctx); err != nil && ctx.Err() == nil {
				d.logger.Warn(ctx, "read the engine's figures failed; keeping the last ones",
					logging.Field{Key: "error", Value: err.Error()})
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	})
}
