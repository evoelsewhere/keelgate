package dockerruntime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// A tool is a folder a sandbox mounts read-only. Its payload is filled once from the tool's image into a named
// volume that every run shares.

// Labels of a tool volume. It does not carry LabelManaged: the sweep of run volumes must leave it in place.
const (
	LabelToolVolume  = "keelgate.tool-volume"
	LabelToolName    = "keelgate.tool"
	LabelToolVersion = "keelgate.tool-version"
)

const (
	toolVolumePrefix = "kg-software-"
	// toolVolumeGrace is how long a tool volume stays after a sweep first saw no sandbox mount it.
	toolVolumeGrace = 14 * 24 * time.Hour
	// toolFillTimeout bounds the copy of one tool into its volume.
	toolFillTimeout = 10 * time.Minute
	// toolComplete marks a volume that holds the whole payload.
	toolComplete = ".complete"
)

// toolFillScript copies the payload of the tool image into the volume mounted at /out, unless it is there already.
// A volume without the mark holds a copy that was cut short, which goes first. The copy is on the disk before the mark,
// which would otherwise outlive a power cut that the files do not.
const toolFillScript = `set -e
[ -f /out/` + toolComplete + ` ] && exit 0
chmod -R u+w /out
find /out -mindepth 1 -delete
cp -a /software/. /out/
sync
touch /out/` + toolComplete

// ToolSpec is one tool of a sandbox.
type ToolSpec struct {
	Name    string
	Version string
	// Image holds the tool's payload in /software, and sh, cp, find, chmod and sync.
	Image string
	// Target is the folder of the sandbox the tool is mounted at.
	Target string
}

// ToolImageError reports a tool whose image the host does not hold and could not pull.
type ToolImageError struct {
	Name    string
	Version string
	Err     error
}

// Detail names the tool. It holds nothing of the engine's answer, because anyone who can read the run reads it.
func (e *ToolImageError) Detail() string {
	return fmt.Sprintf("the image of the software %s %s is not on the host and could not be downloaded", e.Name, e.Version)
}

func (e *ToolImageError) Error() string { return fmt.Sprintf("%s: %v", e.Detail(), e.Err) }

func (e *ToolImageError) Unwrap() error { return e.Err }

// errNoImageID reports an engine that cannot name the image a tool volume is filled from.
var errNoImageID = errors.New("the engine cannot identify an image")

// toolVolume names the volume of a tool: its image's id is part of it, so a new build fills a new volume.
func toolVolume(t ToolSpec, imageID string) string {
	_, id, found := strings.Cut(imageID, ":")
	if !found {
		id = imageID
	}
	return toolVolumePrefix + t.Name + "-" + t.Version + "-" + id[:min(len(id), 12)]
}

// fill is one fill of a tool volume that runs.
type fill struct {
	done chan struct{}
	err  error
}

// toolMounts fills the volume of each tool and returns how the sandbox mounts them. The caller holds volumeUse for
// reading until the sandbox's container exists.
func (d *Driver) toolMounts(ctx context.Context, tools []ToolSpec) ([]Mount, error) {
	var mounts []Mount
	for _, t := range tools {
		volume, err := d.ensureTool(ctx, t)
		if err != nil {
			return nil, fmt.Errorf("tool %s %s: %w", t.Name, t.Version, err)
		}
		mounts = append(mounts, Mount{Volume: volume, Target: t.Target, ReadOnly: true})
	}
	return mounts, nil
}

// ensureTool returns the filled volume of the tool. Callers that need one volume at once share one fill.
func (d *Driver) ensureTool(ctx context.Context, t ToolSpec) (string, error) {
	ids, ok := d.engine.(ImageIdentifier)
	if !ok {
		return "", errNoImageID
	}
	if err := d.engine.EnsureImage(ctx, t.Image); err != nil {
		return "", &ToolImageError{Name: t.Name, Version: t.Version, Err: fmt.Errorf("image %s: %w", t.Image, err)}
	}
	imageID, err := ids.ImageID(ctx, t.Image)
	if err != nil {
		return "", fmt.Errorf("image %s: %w", t.Image, err)
	}
	volume := toolVolume(t, imageID)
	// A use restarts the sweep's clock, also one too short for a sweep to see. It comes before the look at the volume,
	// which another process may be removing.
	if err = d.reg.UseToolVolume(ctx, volume); err != nil {
		return "", err
	}
	held, err := d.holdsToolVolume(ctx, volume)
	if err != nil {
		return "", err
	}
	d.mu.Lock()
	if held && d.toolFilled[volume] {
		d.mu.Unlock()
		return volume, nil
	}
	f := d.fills[volume]
	if f == nil {
		f = &fill{done: make(chan struct{})}
		d.fills[volume] = f
		delete(d.toolFilled, volume)
		// The fill outlives a request that gives up, and others may wait for it.
		fillCtx := context.WithoutCancel(ctx)
		d.bg.Go(func() {
			f.err = d.fillTool(fillCtx, t, volume)
			d.mu.Lock()
			delete(d.fills, volume)
			if f.err == nil {
				d.toolFilled[volume] = true
			}
			d.mu.Unlock()
			close(f.done)
		})
	}
	d.mu.Unlock()
	select {
	case <-f.done:
		return volume, f.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// fillTool creates the volume and fills it with a throwaway container that has no network. It runs as root without
// capabilities, which owns the new volume.
func (d *Driver) fillTool(ctx context.Context, t ToolSpec, volume string) error {
	// Held for the life of the fill, which may outlast the launch that asked for it.
	d.volumeUse.RLock()
	defer d.volumeUse.RUnlock()
	ctx, cancel := context.WithTimeout(ctx, toolFillTimeout)
	defer cancel()
	labels := map[string]string{LabelToolVolume: "true", LabelToolName: t.Name, LabelToolVersion: t.Version}
	if err := d.engine.EnsureVolume(ctx, volume, labels, 0); err != nil {
		return fmt.Errorf("create volume %s: %w", volume, err)
	}
	key, err := newKey()
	if err != nil {
		return err
	}
	d.logger.Info(ctx, "filling a tool volume", logging.Field{Key: "tool", Value: t.Name}, logging.Field{Key: "volume", Value: volume})
	res, err := d.engine.RunOnce(ctx, ContainerSpec{
		Name: "kg-fill-" + key, Image: t.Image, User: "0:0",
		Entrypoint: []string{"/bin/sh", "-c", toolFillScript},
		Mounts:     []Mount{{Volume: volume, Target: "/out"}},
		Memory:     256 << 20, ReadOnlyRootfs: true, CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges"},
		Labels: map[string]string{LabelManaged: "true", LabelKind: "fill"}, Remove: true,
	})
	if err != nil {
		return fmt.Errorf("fill volume %s: %w", volume, err)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("fill volume %s: exit %d: %s", volume, res.ExitCode, strings.TrimSpace(res.Output))
	}
	return nil
}

// holdsToolVolume reports that the engine holds the volume. An engine that cannot list reports false.
func (d *Driver) holdsToolVolume(ctx context.Context, volume string) (bool, error) {
	lister, ok := d.engine.(VolumeLister)
	if !ok {
		return false, nil
	}
	vols, err := lister.ListVolumes(ctx, map[string]string{LabelToolVolume: "true"})
	if err != nil {
		return false, fmt.Errorf("list tool volumes: %w", err)
	}
	return slices.Contains(vols, volume), nil
}

// sweepToolVolumes removes the tool volumes that no sandbox has mounted for toolVolumeGrace. The caller holds
// volumeUse for writing, so no launch is between filling a volume and mounting it. A volume a container mounts,
// running or not, is in use. The registry holds since when a volume is unused, so a restart does not start the time again.
func (d *Driver) sweepToolVolumes(ctx context.Context, lister VolumeLister, infos []ContainerInfo) error {
	vols, err := lister.ListVolumes(ctx, map[string]string{LabelToolVolume: "true"})
	if err != nil {
		return fmt.Errorf("list tool volumes: %w", err)
	}
	mounted := mountedVolumes(infos)
	unused := slices.DeleteFunc(vols, func(v string) bool { return mounted[v] })
	now := d.now()
	before := now.Add(-toolVolumeGrace)
	expired, err := d.reg.UnusedToolVolumes(ctx, unused, now, before)
	if err != nil {
		return err
	}
	var errs []error
	for _, v := range expired {
		d.mu.Lock()
		delete(d.toolFilled, v)
		d.mu.Unlock()
		errs = append(errs, d.reg.RemoveToolVolume(ctx, v, before, func(ctx context.Context) error {
			if removeErr := d.engine.RemoveVolume(ctx, v); removeErr != nil && !errors.Is(removeErr, ErrNotFound) {
				return fmt.Errorf("remove tool volume %s: %w", v, removeErr)
			}
			d.logger.Info(ctx, "removed a tool volume without use", fieldVolume(v))
			return nil
		}))
	}
	return errors.Join(errs...)
}
