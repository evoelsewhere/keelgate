package dockerruntime

import (
	"context"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// What a sandbox and its services used is read from their cgroups while they run
// (docs/adr/2026-12-23-environment-software-and-sizes.md, D9). The engine's API reports no peak on cgroup v2 and
// keelgate has no exec in it, so a throwaway container that sees the host's cgroup tree, read-only, with no network and
// no capability, reads the files. Starting a container takes a second or more, so no removal waits for it: Repair
// reads every usageSampleEvery, and a removal records what was read last. The kernel's peak, CPU time and
// out-of-memory count are cumulative, so a reading holds everything up to its moment.

// kindMeasure labels that container.
const kindMeasure Kind = "measure"

const (
	usageSampleEvery = 30 * time.Second
	// usageReadTimeout bounds one reading.
	usageReadTimeout = 30 * time.Second
)

// measureScript prints "id peak cpu-microseconds oom-kills" for each container id given to it that has a cgroup.
const measureScript = `for id in "$@"; do
  d=$(find /sys/fs/cgroup -type d -name "*$id*" -print -quit 2>/dev/null)
  [ -n "$d" ] || continue
  peak=0; cpu=0; oom=0
  read -r peak < "$d/memory.peak" 2>/dev/null || read -r peak < "$d/memory.current" 2>/dev/null
  while read -r k v; do [ "$k" = usage_usec ] && cpu=$v; done < "$d/cpu.stat"
  while read -r k v; do [ "$k" = oom_kill ] && oom=$v; done < "$d/memory.events"
  echo "$id ${peak:-0} $cpu $oom"
done`

// ContainerUsage is what one container used in its life.
type ContainerUsage struct {
	// Service is the service's name, empty for the sandbox.
	Service string
	// PeakBytes is the highest memory use, zero when it could not be read. It counts the file cache.
	PeakBytes  int64
	LimitBytes int64
	CPUTime    time.Duration
	// OOM reports that the kernel killed a process of the container for running out of memory.
	OOM bool
}

// SandboxUsage is what a run's sandbox and its services used.
type SandboxUsage struct {
	TenantID      string
	RunID         string
	EnvironmentID string
	ContainerID   string
	Ran           time.Duration
	Sandbox       ContainerUsage
	Services      []ContainerUsage
}

// SetUsageSink installs what takes the figures of each removed sandbox. It is called on its own goroutine. Without one
// nothing is measured.
func (d *Driver) SetUsageSink(sink func(context.Context, SandboxUsage)) { d.usageSink = sink }

// SampleUsage reads the figures of the running sandboxes and services, in the background, when a reading is due.
// Repair calls it.
func (d *Driver) SampleUsage(ctx context.Context) error {
	if d.usageSink == nil || d.cfg.Preflight.Image == "" {
		return nil
	}
	d.mu.Lock()
	due := !d.sampling && d.now().Sub(d.sampled) >= usageSampleEvery
	if due {
		d.sampling, d.sampled = true, d.now()
	}
	d.mu.Unlock()
	if !due {
		return nil
	}
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		d.mu.Lock()
		d.sampling = false
		d.mu.Unlock()
		return fmt.Errorf("list containers to measure: %w", err)
	}
	var running []string
	held := map[string]bool{}
	for _, c := range infos {
		if kind := Kind(c.Labels[LabelKind]); kind != KindSandbox && kind != KindService {
			continue
		}
		held[c.ID] = true
		if c.Running {
			running = append(running, c.ID)
		}
	}
	ctx = context.WithoutCancel(ctx)
	d.bg.Go(func() {
		readCtx, cancel := context.WithTimeout(ctx, usageReadTimeout)
		defer cancel()
		read := d.readCgroups(readCtx, running)
		d.mu.Lock()
		defer d.mu.Unlock()
		for id, u := range read {
			last := d.usage[id]
			d.usage[id] = ContainerUsage{
				PeakBytes: max(last.PeakBytes, u.PeakBytes), CPUTime: max(last.CPUTime, u.CPUTime), OOM: last.OOM || u.OOM,
			}
		}
		maps.DeleteFunc(d.usage, func(id string, _ ContainerUsage) bool { return !held[id] })
		d.sampling = false
	})
	return nil
}

// noteOOM keeps that a container ran out of memory, which a restart of it would forget.
func (d *Driver) noteOOM(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	u := d.usage[id]
	u.OOM = true
	d.usage[id] = u
}

// recordUsage hands the figures of a sandbox and its services, which are about to be removed, to the sink. It asks the
// engine only about the containers, so a removal does not wait.
func (d *Driver) recordUsage(ctx context.Context, sandbox ContainerInfo) {
	env, runID, tenantID := sandbox.Labels[LabelEnvironmentID], sandbox.Labels[LabelRun], sandbox.Labels[LabelTenant]
	if d.usageSink == nil || env == "" || runID == "" {
		return
	}
	listed, err := d.engine.ListContainers(ctx, map[string]string{
		LabelManaged: "true", LabelTenant: tenantID, LabelKind: string(KindService), LabelSandboxRun: runID,
	})
	if err != nil {
		d.logger.Warn(ctx, "list the services to record failed", logging.Field{Key: "run_id", Value: runID}, fieldError(err))
	}
	containers := []ContainerInfo{sandbox}
	for _, c := range listed {
		// The listing carries neither the limit nor whether it ran out of memory.
		if info, inspectErr := d.engine.InspectContainer(ctx, c.ID); inspectErr == nil {
			containers = append(containers, info)
		}
	}
	usage := SandboxUsage{TenantID: tenantID, RunID: runID, EnvironmentID: env, ContainerID: sandbox.ID}
	if !sandbox.StartedAt.IsZero() {
		usage.Ran = max(0, d.now().Sub(sandbox.StartedAt))
	}
	for i, c := range containers {
		d.mu.Lock()
		u := d.usage[c.ID]
		d.mu.Unlock()
		u.LimitBytes, u.Service = c.Memory, c.Labels[LabelService]
		if c.OOMKilled {
			u.OOM = true
			u.PeakBytes = max(u.PeakBytes, c.Memory)
		}
		if i == 0 {
			usage.Sandbox = u
		} else {
			usage.Services = append(usage.Services, u)
		}
	}
	sink, sinkCtx := d.usageSink, context.WithoutCancel(storage.Detach(ctx))
	d.bg.Go(func() { sink(sinkCtx, usage) })
}

// readCgroups reads the cgroup files of the running containers ids, by id.
func (d *Driver) readCgroups(ctx context.Context, ids []string) map[string]ContainerUsage {
	out := map[string]ContainerUsage{}
	if len(ids) == 0 {
		return out
	}
	key, err := newKey()
	if err != nil {
		return out
	}
	res, err := d.engine.RunOnce(ctx, ContainerSpec{
		Name: "kg-measure-" + key, Image: d.cfg.Preflight.Image, User: "65534:65534",
		Entrypoint: []string{"/bin/bash", "-c", measureScript, "measure"}, Command: ids, HostCgroups: true,
		Memory: 64 << 20, ReadOnlyRootfs: true, CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges"},
		Labels: map[string]string{LabelManaged: "true", LabelKind: string(kindMeasure)}, Remove: true,
	})
	if err != nil {
		d.logger.Warn(ctx, "read what the sandboxes used failed", fieldError(err))
		return out
	}
	for line := range strings.Lines(res.Output) {
		f := strings.Fields(line)
		if len(f) != 4 {
			continue
		}
		peak, _ := strconv.ParseInt(f[1], 10, 64)
		cpu, _ := strconv.ParseInt(f[2], 10, 64)
		oom, _ := strconv.ParseInt(f[3], 10, 64)
		out[f[0]] = ContainerUsage{PeakBytes: peak, CPUTime: time.Duration(cpu) * time.Microsecond, OOM: oom > 0}
	}
	return out
}
