package dockerruntime

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Check names one capability the preflight verifies (docs/adr/2026-12-15-docker-runtime.md, Decision 9).
type Check string

// The preflight checks, in the order they run.
const (
	CheckAPIVersion      Check = "engine-api-version"
	CheckCgroupV2        Check = "cgroup-v2"
	CheckControllers     Check = "rootless-cgroup-controllers"
	CheckInternalNetwork Check = "internal-network-static-address"
	CheckMemoryUpdate    Check = "memory-reservation-update"
	CheckLandlock        Check = "landlock"
	CheckNoExternalDNS   Check = "no-external-dns"
)

// preflightHost is a public name an agent container must not resolve on an internal network.
const preflightHost = "example.com"

// PreflightError names the capability the engine lacks and how to fix it.
type PreflightError struct {
	Check  Check
	Detail string
	Fix    string
}

func (e *PreflightError) Error() string {
	return fmt.Sprintf("engine preflight failed: %s: %s. %s", e.Check, e.Detail, e.Fix)
}

// Preflight verifies that the engine can run the driver's design. It fails on the first missing capability with an
// error that names it. keelgate-agents runs it at startup, and `make setup` runs it too.
func (d *Driver) Preflight(ctx context.Context) error {
	skip := func(c Check) bool { return slices.Contains(d.cfg.Preflight.Skip, c) }
	info, err := d.engine.Info(ctx)
	if err != nil {
		return fmt.Errorf("engine preflight failed: reach the container engine: %w. Check the socket or socket proxy address", err)
	}
	d.noteEngine(info)
	if !skip(CheckAPIVersion) && compareVersion(info.APIVersion, MinAPIVersion) < 0 {
		return &PreflightError{CheckAPIVersion, fmt.Sprintf("%s serves API %s, and the driver needs %s", info.Name, info.APIVersion, MinAPIVersion),
			"Upgrade to Docker Engine 25 or later, or Podman 5 or later"}
	}
	if !skip(CheckCgroupV2) && info.CgroupVersion != "2" {
		return &PreflightError{CheckCgroupV2, fmt.Sprintf("the engine uses cgroup v%s", info.CgroupVersion),
			"Boot the host with cgroup v2 (systemd.unified_cgroup_hierarchy=1)"}
	}
	if !skip(CheckControllers) && info.Rootless {
		for _, c := range []string{"memory", "pids"} {
			if !slices.Contains(info.CgroupControllers, c) {
				return &PreflightError{CheckControllers, fmt.Sprintf("the %s controller is not delegated to the rootless engine", c),
					"Delegate the controllers: set Delegate=memory pids cpu io in /etc/systemd/system/user@.service.d/delegate.conf"}
			}
		}
	}
	return d.preflightContainers(ctx, skip)
}

// preflightContainers runs the checks that need a network and a container.
func (d *Driver) preflightContainers(ctx context.Context, skip func(Check) bool) error {
	cfg := d.cfg.Preflight
	ctx = context.WithoutCancel(ctx)
	key, err := newKey()
	if err != nil {
		return err
	}
	if !skip(CheckInternalNetwork) || !skip(CheckMemoryUpdate) || !skip(CheckNoExternalDNS) {
		if cfg.Image == "" {
			return &PreflightError{CheckInternalNetwork, "agents.runtime.preflightImage is empty", "Set it to an image that has sleep and getent"}
		}
		if pullErr := d.engine.EnsureImage(ctx, cfg.Image); pullErr != nil {
			return &PreflightError{CheckInternalNetwork, "cannot get the preflight image " + cfg.Image + ": " + pullErr.Error(), "Set agents.runtime.preflightImage to an image the engine can pull"}
		}
		all, listErr := d.engine.ListNetworks(ctx, map[string]string{LabelManaged: "true"})
		if listErr != nil {
			return fmt.Errorf("engine preflight failed: list networks: %w", listErr)
		}
		subnet, subnetErr := d.freeSubnet(all)
		if subnetErr != nil {
			return &PreflightError{CheckInternalNetwork, subnetErr.Error(), "Widen agents.runtime.subnetPool"}
		}
		name := "kg-preflight-" + key
		if _, netErr := d.engine.EnsureNetwork(ctx, NetworkSpec{
			Name: name, Subnet: subnet, Gateway: hostAddr(subnet, 1), Internal: true,
			Labels: map[string]string{LabelManaged: "true", LabelKind: "preflight"},
		}); netErr != nil {
			return &PreflightError{CheckInternalNetwork, "cannot create an internal network: " + netErr.Error(),
				"Use an engine that supports `internal: true` bridge networks (netavark on Podman)"}
		}
		defer func() { _ = d.engine.RemoveNetwork(ctx, name) }()
		if err = d.preflightNetworkAndUpdate(ctx, name, subnet, key, skip); err != nil {
			return err
		}
		if !skip(CheckNoExternalDNS) {
			if err = d.preflightDNS(ctx, name, subnet, key); err != nil {
				return err
			}
		}
	}
	if !skip(CheckLandlock) {
		return d.preflightLandlock(ctx, key)
	}
	return nil
}

func (d *Driver) preflightSpec(key, network string, addr Endpoint) ContainerSpec {
	return ContainerSpec{
		Name: "kg-preflight-" + key, Image: d.cfg.Preflight.Image, Command: []string{"sleep", "60"},
		Network: network, Endpoint: addr, Memory: 64 << 20, MemoryReservation: 32 << 20,
		CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges"}, ReadOnlyRootfs: true,
		Labels: map[string]string{LabelManaged: "true", LabelKind: "preflight"}, StopTimeout: time.Second,
	}
}

// preflightNetworkAndUpdate starts a container at a static address on an internal network and updates its memory
// reservation in place.
func (d *Driver) preflightNetworkAndUpdate(ctx context.Context, network string, subnet netip.Prefix, key string, skip func(Check) bool) error {
	want := hostAddr(subnet, InstanceBase)
	id, err := d.engine.CreateContainer(ctx, d.preflightSpec(key, network, Endpoint{Addr: want}))
	if err != nil {
		return &PreflightError{CheckInternalNetwork, "cannot create a container on an internal network at a static address: " + err.Error(),
			"Use an engine that supports static addresses on user-defined networks"}
	}
	defer func() { _ = d.engine.RemoveContainer(ctx, id) }()
	if err = d.engine.StartContainer(ctx, id); err != nil {
		return &PreflightError{CheckInternalNetwork, "cannot start the throwaway container: " + err.Error(), "Check that the image " + d.cfg.Preflight.Image + " can be pulled and run"}
	}
	info, err := d.engine.InspectContainer(ctx, id)
	if err != nil {
		return fmt.Errorf("engine preflight failed: inspect the throwaway container: %w", err)
	}
	if got := info.Addrs[network]; got != want {
		return &PreflightError{CheckInternalNetwork, fmt.Sprintf("the container asked for %s on an internal network got %s", want, got),
			"Use an engine that honors static addresses"}
	}
	if !skip(CheckMemoryUpdate) {
		if err = d.engine.UpdateContainer(ctx, id, Resources{MemoryReservation: 16 << 20}); err != nil {
			return &PreflightError{CheckMemoryUpdate, "cannot update a running container's memory reservation: " + err.Error(),
				"Use cgroup v2, and for a rootless engine delegate the memory controller"}
		}
		got, inspectErr := d.engine.InspectContainer(ctx, id)
		if inspectErr == nil && got.MemoryReservation != 16<<20 {
			return &PreflightError{CheckMemoryUpdate, "the engine accepted the update and did not apply it", "Use cgroup v2 with the memory controller"}
		}
	}
	return nil
}

// preflightDNS resolves a public name from a container on an internal network, which must fail. The embedded DNS
// server of an internal network must not forward external lookups, or an agent could tunnel data through DNS
// (docs/adr/2026-12-15-docker-runtime.md, Decision 2).
func (d *Driver) preflightDNS(ctx context.Context, network string, subnet netip.Prefix, key string) error {
	spec := d.preflightSpec(key+"-dns", network, Endpoint{Addr: hostAddr(subnet, InstanceBase+1)})
	spec.Command = []string{"getent", "hosts", preflightHost}
	spec.Remove = true
	res, err := d.engine.RunOnce(ctx, spec)
	if err != nil {
		return fmt.Errorf("engine preflight failed: run the DNS probe: %w", err)
	}
	if res.ExitCode == 0 {
		return &PreflightError{CheckNoExternalDNS, "a container on an internal network resolved " + preflightHost,
			"Set agents.runtime.dns to the proxy's stub resolver, which answers only the platform aliases"}
	}
	return nil
}

// preflightLandlock proves the kernel can create a Landlock ruleset for a container, which keelgate-session-runner needs.
func (d *Driver) preflightLandlock(ctx context.Context, key string) error {
	cfg := d.cfg.Preflight
	required := max(cfg.RequiredLandlockABI, 1)
	if cfg.Image == "" || len(cfg.LandlockCommand) == 0 {
		if cfg.ProbeLandlock == nil {
			return &PreflightError{CheckLandlock, "no Landlock probe is configured", "Set agents.runtime.preflightImage and the probe command"}
		}
		if abi := cfg.ProbeLandlock(); abi < required {
			return &PreflightError{CheckLandlock, fmt.Sprintf("the kernel has Landlock ABI v%d, below v%d", abi, required),
				"Enable Landlock (CONFIG_SECURITY_LANDLOCK and lsm=landlock), which the WSL2 kernel includes, or set agents.sessionManager.landlock to bestEffort"}
		}
		return nil
	}
	spec := ContainerSpec{
		Name: "kg-preflight-" + key + "-landlock", Image: cfg.Image, Command: cfg.LandlockCommand,
		Memory: 64 << 20, CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges"}, ReadOnlyRootfs: true,
		Labels: map[string]string{LabelManaged: "true", LabelKind: "preflight"}, Remove: true,
	}
	res, err := d.engine.RunOnce(ctx, spec)
	if err != nil {
		return fmt.Errorf("engine preflight failed: run the Landlock probe: %w", err)
	}
	if res.ExitCode != 0 {
		return &PreflightError{CheckLandlock, "a throwaway container cannot create a Landlock ruleset: " + strings.TrimSpace(res.Output),
			"Enable Landlock in the host kernel, and check the engine's seccomp profile allows landlock_create_ruleset"}
	}
	return nil
}

// compareVersion compares two "major.minor" versions.
func compareVersion(a, b string) int {
	aMajor, aMinor := versionParts(a)
	bMajor, bMinor := versionParts(b)
	return cmp.Or(cmp.Compare(aMajor, bMajor), cmp.Compare(aMinor, bMinor))
}

func versionParts(v string) (major, minor int) {
	first, rest, _ := strings.Cut(v, ".")
	second, _, _ := strings.Cut(rest, ".")
	major, _ = strconv.Atoi(first)
	minor, _ = strconv.Atoi(second)
	return major, minor
}

// Reconcile aligns the registry with the engine at startup: an instance without a container is marked lost, a
// draining instance and a pool instance that stopped with the host or is outdated are removed, and so is a container, volume
// or preflight leftover the registry does not know. The scaler replaces a bound instance that stopped or is outdated.
func (d *Driver) Reconcile(ctx context.Context) error {
	if err := d.SyncNetworkTable(ctx); err != nil {
		return err
	}
	template, err := d.poolTemplate(ctx)
	if err != nil {
		return fmt.Errorf("read the pool template: %w", err)
	}
	d.mu.Lock()
	d.template = template
	d.mu.Unlock()
	recs, err := d.reg.ListAll(ctx)
	if err != nil {
		return fmt.Errorf("list instances: %w", err)
	}
	infos, err := d.engine.ListContainers(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}
	byID := make(map[string]ContainerInfo, len(infos))
	for _, c := range infos {
		byID[c.ID] = c
	}
	known := make(map[string]bool, len(recs))
	tenants := map[string]bool{}
	var errs []error
	for _, r := range recs {
		known[r.ID] = true
		tenants[r.TenantID] = true
		info, present := byID[r.ID]
		errs = append(errs, d.reconcileRecord(ctx, r, info, present))
	}
	errs = append(errs, d.removeUnknown(ctx, infos, known))
	d.removeOrphanVolumes(ctx, infos)
	d.removePreflightNetworks(ctx)
	for t := range tenants {
		d.fillPoolAsync(t)
	}
	return errors.Join(errs...)
}

// reconcileRecord marks a row without a container lost, and removes an instance no one will finish or use.
func (d *Driver) reconcileRecord(ctx context.Context, r Record, info ContainerInfo, present bool) error {
	if !present {
		d.logger.Warn(ctx, "runtime instance lost: its container is gone", fieldInstance(r.ID))
		if err := d.reg.SetState(ctx, r.ID, StateLost); err != nil && !errors.Is(err, ErrNoRecord) {
			return err
		}
		return nil
	}
	// A creation a crash cut short has no owner left to finish it.
	if r.State == StateDraining || r.State == StateCreating || r.Kind == KindPool && !d.usable(info) {
		d.removeAsync(ctx, r, d.cfg.DeleteGrace)
	}
	return nil
}

// removeUnknown removes the containers the registry does not know.
func (d *Driver) removeUnknown(ctx context.Context, infos []ContainerInfo, known map[string]bool) error {
	// A service holds no row. It stays with a sandbox that stays.
	orphan := map[string]bool{}
	for _, c := range orphanServices(infos, func(sandbox ContainerInfo) bool { return known[sandbox.ID] }) {
		orphan[c.ID] = true
	}
	// Before any service of theirs goes.
	for _, c := range infos {
		if c.Labels[LabelKind] == string(KindSandbox) && !known[c.ID] {
			if info, err := d.engine.InspectContainer(ctx, c.ID); err == nil {
				d.measureSandbox(ctx, info)
			}
		}
	}
	var errs []error
	for _, c := range infos {
		if c.Labels[LabelKind] == string(KindService) && !orphan[c.ID] {
			continue
		}
		// A preflight container that still runs may belong to another replica that is starting.
		if known[c.ID] || (c.Labels[LabelKind] == "preflight" && !stopped(c)) {
			continue
		}
		if err := d.engine.RemoveContainer(ctx, c.ID); err != nil && !errors.Is(err, ErrNotFound) {
			errs = append(errs, fmt.Errorf("remove orphan container %s: %w", c.ID, err))
			continue
		}
		d.logger.Warn(ctx, "removed a runtime container the registry does not know", fieldInstance(c.ID))
	}
	return errors.Join(errs...)
}

// removePreflightNetworks removes the networks an interrupted preflight left, which would each hold a tenant subnet. The
// engine refuses to remove one that is in use, so the network of a preflight still running stays.
func (d *Driver) removePreflightNetworks(ctx context.Context) {
	nets, err := d.engine.ListNetworks(ctx, map[string]string{LabelManaged: "true", LabelKind: "preflight"})
	if err != nil {
		return
	}
	for _, n := range nets {
		_ = d.engine.RemoveNetwork(ctx, n.Name)
	}
}

// mountedVolumes are the volumes the containers mount.
func mountedVolumes(infos []ContainerInfo) map[string]bool {
	used := map[string]bool{}
	for _, c := range infos {
		for _, m := range c.Mounts {
			used[m.Volume] = true
		}
	}
	return used
}

// removeOrphanVolumes removes the managed volumes that no container mounts.
func (d *Driver) removeOrphanVolumes(ctx context.Context, infos []ContainerInfo) {
	lister, ok := d.engine.(VolumeLister)
	if !ok {
		return
	}
	vols, err := lister.ListVolumes(ctx, map[string]string{LabelManaged: "true"})
	if err != nil {
		return
	}
	used := mountedVolumes(infos)
	for _, v := range vols {
		if !used[v] {
			d.dropVolumes(ctx, []string{v})
		}
	}
}
