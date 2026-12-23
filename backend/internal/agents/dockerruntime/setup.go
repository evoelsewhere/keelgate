package dockerruntime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The home folder a setup script prepared is kept in a volume of its own, and the next sandbox with the same key
// starts from a copy of it (docs/adr/2026-12-23-environment-software-and-sizes.md, D8). The caller decides the key and
// how long a volume lives.

// Labels of setups.
const (
	// LabelSetupVolume marks a volume that holds a prepared home folder. It does not carry LabelManaged: the sweep of
	// run volumes must leave it in place.
	LabelSetupVolume = "keelgate.setup-volume"
	// LabelSetup records on a sandbox the key of the setup it was created for.
	LabelSetup = "keelgate.setup"
	// LabelSetupRestored marks a sandbox whose home folder started as a copy of the kept one.
	LabelSetupRestored = "keelgate.setup-restored"
)

const (
	setupVolumePrefix = "kg-setup-"
	// homeSubpath is the directory of a sandbox's volume that is its home folder.
	homeSubpath = "home"
	// setupCopyTimeout bounds one copy of a home folder.
	setupCopyTimeout = 10 * time.Minute
	// setupVolumeRoom is what a setup volume holds above the limit of a home folder, so that the copy itself says that
	// a folder is too large.
	setupVolumeRoom = 64 << 20
)

// SetupRequest asks for a sandbox that belongs to the setup named by Key.
type SetupRequest struct {
	Key string
	// Restore copies the kept home folder into the new sandbox, when there is one.
	Restore bool
}

// ErrSetupTooLarge refuses to keep a home folder above the limit.
var ErrSetupTooLarge = errors.New("the home folder is larger than what is kept")

// SetupVolume names the volume of a setup.
func SetupVolume(key string) string { return setupVolumePrefix + key }

// The folder is what a script left, so nothing about it is trusted. cp -a copies a symbolic link as a link and keeps
// modes, so nothing outside the folder is read or written, and du does not follow links either. A process that the
// script left running can write while the folder is copied, so the size of the copy is watched until it ends. The names
// of a million files that cannot be read would fill the log of the container, so cp ends after the first errors. The
// copy is on the disk before it is marked complete, since a mark outlives a power cut that its files do not.
const (
	saveSetupScript = `set -o pipefail
size() { du -sk "$1" 2>/dev/null | cut -f1; }
fits() { [ -n "$1" ] || exit 1; [ "$1" -le "$limit" ] && return; echo "$(($1*1024))"; exit 4; }
limit=$0
rm -f /workspaces/.complete || exit 1
if [ -e /workspaces/home ]; then chmod -R u+rwX /workspaces/home 2>/dev/null; rm -rf /workspaces/home 2>/dev/null; fi
fits "$(size /in)"
mkdir /workspaces/home || exit 1
{ cp -a /in/. /workspaces/home/ 2>&1 | head -c 2000; } &
copy=$! pause=0.1
while kill -0 $copy 2>/dev/null; do
  sleep $pause
  pause=1
  fits "$(size /workspaces/home)"
done
wait $copy || exit 1
kib=$(size /workspaces/home)
fits "$kib"
sync -f /workspaces && touch /workspaces/.complete || exit 1
echo
echo "$((kib*1024))"`
	restoreSetupScript = `set -o pipefail
[ -f /in/.complete ] || exit 3
if ! cp -a /in/home/. /workspaces/ 2>&1 | head -c 2000; then
  chmod -R u+rwX /workspaces 2>/dev/null; find /workspaces -mindepth 1 -delete 2>/dev/null; exit 4
fi`
)

// setupCopy is the throwaway container that copies a home folder. It has no network.
func setupCopy(name, image, user, script, arg string, mounts []Mount, labels map[string]string) ContainerSpec {
	return ContainerSpec{
		Name: name, Image: image, User: user, Entrypoint: []string{"/bin/bash", "-c", script, arg}, Mounts: mounts,
		Memory: 256 << 20, ReadOnlyRootfs: true, CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges"},
		Labels: labels, Remove: true,
	}
}

// restoreSetup copies the kept home folder of req's setup into the sandbox's volume, before the sandbox exists, and
// reports whether it did. A missing or incomplete copy is not an error: the sandbox starts empty.
func (d *Driver) restoreSetup(ctx context.Context, req SandboxRequest) (bool, error) {
	volume := SetupVolume(req.Setup.Key)
	defer d.lockRun(volume)()
	held, err := d.holdsSetupVolume(ctx, volume)
	if err != nil || !held {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, setupCopyTimeout)
	defer cancel()
	res, err := d.engine.RunOnce(ctx, setupCopy("kg-restore-"+req.RunID, req.helperImage(), req.User, restoreSetupScript, "restore",
		[]Mount{{Volume: volume, Target: "/in", ReadOnly: true}, {Volume: SandboxVolume(req.RunID), Subpath: homeSubpath, Target: dirsRoot}},
		map[string]string{LabelManaged: "true", LabelTenant: req.TenantID, LabelRun: req.RunID}))
	if err != nil {
		return false, fmt.Errorf("restore the home folder: %w", err)
	}
	switch res.ExitCode {
	case 0:
		return true, nil
	case 3:
		return false, nil
	}
	d.logger.Warn(ctx, "restoring a home folder failed", fieldVolume(volume), fieldError(errors.New(strings.TrimSpace(res.Output))))
	return false, nil
}

// SaveSetup keeps a copy of the home folder of the run's sandbox under key, at most maxBytes large, and returns its
// size.
func (d *Driver) SaveSetup(ctx context.Context, tenantID, runID, key string, maxBytes int64) (int64, error) {
	info, found, err := d.sandboxContainer(ctx, tenantID, runID)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, fmt.Errorf("%w: the run has no sandbox", ErrSandboxUnusable)
	}
	volume := SetupVolume(key)
	defer d.lockRun(volume)()
	ctx, cancel := context.WithTimeout(ctx, setupCopyTimeout)
	defer cancel()
	if err = d.ensureVolume(ctx, volume, map[string]string{LabelSetupVolume: "true", LabelTenant: tenantID}, maxBytes+setupVolumeRoom); err != nil {
		return 0, fmt.Errorf("create volume %s: %w", volume, err)
	}
	suffix, err := newKey()
	if err != nil {
		return 0, err
	}
	user := info.User
	res, err := d.engine.RunOnce(ctx, setupCopy("kg-save-"+suffix, d.cfg.Preflight.Image, user, saveSetupScript,
		strconv.FormatInt(maxBytes>>10, 10),
		[]Mount{{Volume: SandboxVolume(runID), Subpath: homeSubpath, Target: "/in", ReadOnly: true}, {Volume: volume, Target: dirsRoot}},
		map[string]string{LabelManaged: "true", LabelTenant: tenantID, LabelRun: runID}))
	size, _ := strconv.ParseInt(strings.TrimSpace(lastLine(res.Output)), 10, 64)
	switch {
	case err != nil:
		err = fmt.Errorf("copy the home folder: %w", err)
	case res.ExitCode == 4:
		err = fmt.Errorf("%w: %d MiB, and the limit is %d MiB", ErrSetupTooLarge, size>>20, maxBytes>>20)
	case res.ExitCode != 0:
		err = fmt.Errorf("copy the home folder: exit %d: %s", res.ExitCode, strings.TrimSpace(res.Output))
	default:
		return size, nil
	}
	d.dropVolume(context.WithoutCancel(ctx), volume)
	return 0, err
}

// lastLine is the last line of out: cp may warn before the size.
func lastLine(out string) string {
	out = strings.TrimSpace(out)
	return out[strings.LastIndex(out, "\n")+1:]
}

// RemoveSetup removes the kept home folder of key. A missing one is not an error.
func (d *Driver) RemoveSetup(ctx context.Context, key string) error {
	volume := SetupVolume(key)
	defer d.lockRun(volume)()
	if err := d.engine.RemoveVolume(ctx, volume); err != nil && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("remove volume %s: %w", volume, err)
	}
	return nil
}

// SetupKeys lists the keys that have a volume.
func (d *Driver) SetupKeys(ctx context.Context) ([]string, error) {
	return d.setupKeys(ctx, map[string]string{LabelSetupVolume: "true"})
}

func (d *Driver) setupKeys(ctx context.Context, labels map[string]string) ([]string, error) {
	lister, ok := d.engine.(VolumeLister)
	if !ok {
		return nil, nil
	}
	vols, err := lister.ListVolumes(ctx, labels)
	if err != nil {
		return nil, fmt.Errorf("list setup volumes: %w", err)
	}
	keys := make([]string, 0, len(vols))
	for _, v := range vols {
		keys = append(keys, strings.TrimPrefix(v, setupVolumePrefix))
	}
	return keys, nil
}

func (d *Driver) holdsSetupVolume(ctx context.Context, volume string) (bool, error) {
	keys, err := d.SetupKeys(ctx)
	return slices.Contains(keys, strings.TrimPrefix(volume, setupVolumePrefix)), err
}

// removeTenantSetups removes the kept home folders of the tenant's agents.
func (d *Driver) removeTenantSetups(ctx context.Context, tenantID string) error {
	keys, err := d.setupKeys(ctx, map[string]string{LabelSetupVolume: "true", LabelTenant: tenantID})
	if err != nil {
		return err
	}
	var errs []error
	for _, key := range keys {
		errs = append(errs, d.RemoveSetup(ctx, key))
	}
	return errors.Join(errs...)
}
