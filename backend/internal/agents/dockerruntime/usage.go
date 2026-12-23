package dockerruntime

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// What a sandbox and its services used is read from their cgroups just before they are removed
// (docs/adr/2026-12-23-environment-software-and-sizes.md, D9). The engine's API reports no peak on cgroup v2 and
// keelgate has no exec in it, so a throwaway container that sees the host's cgroup tree, read-only, with no network and
// no capability, reads the files.

// kindMeasure labels that container.
const kindMeasure Kind = "measure"

// measureTimeout bounds what a removal waits for the figures.
const measureTimeout = 5 * time.Second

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

// measureSandbox reads the figures of the sandbox and its services while they still exist and hands them to the sink.
// A failure loses the figures and never holds up the removal for longer than measureTimeout.
func (d *Driver) measureSandbox(ctx context.Context, sandbox ContainerInfo) {
	env, runID, tenantID := sandbox.Labels[LabelEnvironmentID], sandbox.Labels[LabelRun], sandbox.Labels[LabelTenant]
	if d.usageSink == nil || env == "" || runID == "" || d.cfg.Preflight.Image == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, measureTimeout)
	defer cancel()
	listed, err := d.engine.ListContainers(ctx, map[string]string{
		LabelManaged: "true", LabelTenant: tenantID, LabelKind: string(KindService), LabelSandboxRun: runID,
	})
	if err != nil {
		d.logger.Warn(ctx, "list the services to measure failed", logging.Field{Key: "run_id", Value: runID}, fieldError(err))
	}
	containers := []ContainerInfo{sandbox}
	for _, c := range listed {
		// The listing carries neither the limit nor whether it ran out of memory.
		if info, inspectErr := d.engine.InspectContainer(ctx, c.ID); inspectErr == nil {
			containers = append(containers, info)
		}
	}
	var running []string
	for _, c := range containers {
		if c.Running {
			running = append(running, c.ID)
		}
	}
	read := d.readCgroups(ctx, runID, running)
	usage := SandboxUsage{TenantID: tenantID, RunID: runID, EnvironmentID: env, ContainerID: sandbox.ID}
	if !sandbox.StartedAt.IsZero() {
		usage.Ran = max(0, d.now().Sub(sandbox.StartedAt))
	}
	for i, c := range containers {
		u := read[c.ID]
		u.LimitBytes, u.Service = c.Memory, c.Labels[LabelService]
		if c.OOMKilled {
			u.OOM = true
			if u.PeakBytes == 0 {
				u.PeakBytes = c.Memory
			}
		}
		if i == 0 {
			usage.Sandbox = u
		} else {
			usage.Services = append(usage.Services, u)
		}
	}
	sink, sinkCtx := d.usageSink, storage.Detach(ctx)
	d.bg.Go(func() { sink(context.WithoutCancel(sinkCtx), usage) })
}

// readCgroups reads the cgroup files of the running containers ids, by id.
func (d *Driver) readCgroups(ctx context.Context, runID string, ids []string) map[string]ContainerUsage {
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
		Labels: map[string]string{LabelManaged: "true", LabelKind: string(kindMeasure), LabelSandboxRun: runID}, Remove: true,
	})
	if err != nil {
		d.logger.Warn(ctx, "read what a sandbox used failed", logging.Field{Key: "run_id", Value: runID}, fieldError(err))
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
