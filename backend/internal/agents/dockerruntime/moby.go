package dockerruntime

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// Moby is the Engine on the Docker Engine API. Docker Engine, Docker Desktop and Podman's Docker-compatible
// socket all serve it. keelgate-agents reaches it through the socket proxy (cmd/keelgate-agents/README.md).
type Moby struct {
	cli *client.Client
	// logDriver is the engine's default log driver as Info last read it. Empty before, and on an engine that names none.
	logDriver atomic.Pointer[string]
}

// NewMoby connects to the engine at host, such as "unix:///var/run/docker.sock" or "tcp://socket-proxy:2375".
// An empty host takes DOCKER_HOST, then the default socket. The API version is negotiated down to what the
// engine serves.
func NewMoby(host string) (*Moby, error) {
	from := client.WithHostFromEnv()
	if host != "" {
		from = client.WithHost(host)
	}
	cli, err := client.New(from)
	if err != nil {
		return nil, fmt.Errorf("create the engine client: %w", err)
	}
	return &Moby{cli: cli}, nil
}

// mapErr turns the engine's error classes into the driver's sentinels.
func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case cerrdefs.IsNotFound(err):
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case cerrdefs.IsConflict(err), cerrdefs.IsAlreadyExists(err):
		if strings.Contains(strings.ToLower(err.Error()), "address already in use") {
			return fmt.Errorf("%w: %w", ErrAddrInUse, err)
		}
		return fmt.Errorf("%w: %w", ErrExists, err)
	case strings.Contains(strings.ToLower(err.Error()), "address already in use"),
		strings.Contains(strings.ToLower(err.Error()), "address already in use by"):
		return fmt.Errorf("%w: %w", ErrAddrInUse, err)
	}
	return err
}

func (m *Moby) Info(ctx context.Context) (EngineInfo, error) {
	ping, err := m.cli.Ping(ctx, client.PingOptions{NegotiateAPIVersion: true})
	if err != nil {
		return EngineInfo{}, err
	}
	res, err := m.cli.Info(ctx, client.InfoOptions{})
	if err != nil {
		return EngineInfo{}, err
	}
	in := res.Info
	m.logDriver.Store(&in.LoggingDriver)
	out := EngineInfo{
		APIVersion: ping.APIVersion, CgroupVersion: in.CgroupVersion, MemTotal: in.MemTotal, NCPU: in.NCPU,
		Name: strings.TrimSpace(in.Name + " " + in.ServerVersion),
	}
	for _, o := range in.SecurityOptions {
		if strings.Contains(o, "rootless") {
			out.Rootless = true
		}
	}
	// The engine reports no controller list. A rootless daemon without the memory or pids controller
	// delegated reports the limit as unsupported.
	if in.MemoryLimit {
		out.CgroupControllers = append(out.CgroupControllers, "memory")
	}
	if in.PidsLimit {
		out.CgroupControllers = append(out.CgroupControllers, "pids")
	}
	return out, nil
}

func (m *Moby) EnsureNetwork(ctx context.Context, spec NetworkSpec) (Network, error) {
	existing, err := m.cli.NetworkInspect(ctx, spec.Name, client.NetworkInspectOptions{})
	if err == nil {
		return fromNetwork(existing.Network.Network), nil
	}
	if !cerrdefs.IsNotFound(err) {
		return Network{}, mapErr(err)
	}
	enable := true
	_, err = m.cli.NetworkCreate(ctx, spec.Name, client.NetworkCreateOptions{
		Driver: "bridge", Internal: spec.Internal, EnableIPv4: &enable, Labels: spec.Labels,
		IPAM: &network.IPAM{Driver: "default", Config: []network.IPAMConfig{{Subnet: spec.Subnet, Gateway: spec.Gateway}}},
	})
	if err != nil {
		return Network{}, mapErr(err)
	}
	created, err := m.cli.NetworkInspect(ctx, spec.Name, client.NetworkInspectOptions{})
	if err != nil {
		return Network{}, mapErr(err)
	}
	return fromNetwork(created.Network.Network), nil
}

func fromNetwork(n network.Network) Network {
	out := Network{ID: n.ID, Name: n.Name, Internal: n.Internal, Labels: n.Labels}
	for _, c := range n.IPAM.Config {
		if c.Subnet.IsValid() && c.Subnet.Addr().Is4() {
			out.Subnet = c.Subnet
		}
	}
	return out
}

func (m *Moby) ListNetworks(ctx context.Context, labels map[string]string) ([]Network, error) {
	res, err := m.cli.NetworkList(ctx, client.NetworkListOptions{Filters: labelFilters(labels)})
	if err != nil {
		return nil, mapErr(err)
	}
	var out []Network
	for _, n := range res.Items {
		out = append(out, fromNetwork(n.Network))
	}
	return out, nil
}

func (m *Moby) ConnectNetwork(ctx context.Context, name, containerID string, ep Endpoint) error {
	settings := &network.EndpointSettings{Aliases: ep.Aliases}
	if ep.Addr.IsValid() {
		settings.IPAMConfig = &network.EndpointIPAMConfig{IPv4Address: ep.Addr}
	}
	_, err := m.cli.NetworkConnect(ctx, name, client.NetworkConnectOptions{Container: containerID, EndpointConfig: settings})
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "already exists in network") {
		return nil
	}
	return mapErr(err)
}

// DisconnectNetwork implements Engine.
func (m *Moby) DisconnectNetwork(ctx context.Context, name, containerID string) error {
	_, err := m.cli.NetworkDisconnect(ctx, name, client.NetworkDisconnectOptions{Container: containerID, Force: true})
	if err != nil && (cerrdefs.IsNotFound(err) || strings.Contains(strings.ToLower(err.Error()), "is not connected to")) {
		return nil
	}
	return mapErr(err)
}

func (m *Moby) RemoveNetwork(ctx context.Context, name string) error {
	_, err := m.cli.NetworkRemove(ctx, name, client.NetworkRemoveOptions{})
	return mapErr(err)
}

func (m *Moby) EnsureVolume(ctx context.Context, name string, labels map[string]string, size int64) error {
	opts := client.VolumeCreateOptions{Name: name, Labels: labels}
	if size > 0 {
		opts.DriverOpts = map[string]string{"size": strconv.FormatInt(size, 10)}
	}
	_, err := m.cli.VolumeCreate(ctx, opts)
	return mapErr(err)
}

func (m *Moby) RemoveVolume(ctx context.Context, name string) error {
	_, err := m.cli.VolumeRemove(ctx, name, client.VolumeRemoveOptions{})
	return mapErr(err)
}

// ListVolumes implements VolumeLister.
func (m *Moby) ListVolumes(ctx context.Context, labels map[string]string) ([]string, error) {
	res, err := m.cli.VolumeList(ctx, client.VolumeListOptions{Filters: labelFilters(labels)})
	if err != nil {
		return nil, mapErr(err)
	}
	var out []string
	for _, v := range res.Items {
		out = append(out, v.Name)
	}
	return out, nil
}

// labelFilters builds the label filter of a list call.
func labelFilters(labels map[string]string) client.Filters {
	f := client.Filters{}
	for k, v := range labels {
		f.Add("label", k+"="+v)
	}
	return f
}

// containerConfigs turns a spec into the engine's create request.
func containerConfigs(spec ContainerSpec) (*container.Config, *container.HostConfig, *network.NetworkingConfig) {
	cfg := &container.Config{
		Image: spec.Image, Cmd: spec.Command, Entrypoint: spec.Entrypoint, Env: spec.Env, Labels: spec.Labels,
		User: spec.User, WorkingDir: spec.WorkingDir,
	}
	if spec.StopTimeout > 0 {
		secs := int(spec.StopTimeout / time.Second)
		cfg.StopTimeout = &secs
	}
	if h := spec.Healthcheck; h != nil {
		cfg.Healthcheck = &container.HealthConfig{Test: h.Test, Interval: h.Interval, Timeout: h.Timeout, Retries: h.Retries, StartPeriod: h.StartPeriod}
	}
	host := &container.HostConfig{
		NetworkMode: container.NetworkMode(spec.Network), ReadonlyRootfs: spec.ReadOnlyRootfs,
		CapDrop: spec.CapDrop, CapAdd: spec.CapAdd, SecurityOpt: spec.SecurityOpt, AutoRemove: spec.Remove,
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled},
		Resources:     container.Resources{Memory: spec.Memory, MemoryReservation: spec.MemoryReservation, NanoCPUs: spec.NanoCPUs},
	}
	if spec.LogBytes > 0 {
		// Two files, because a single one is emptied when it is full.
		host.LogConfig = container.LogConfig{Type: "json-file", Config: map[string]string{
			"max-size": strconv.FormatInt(spec.LogBytes/2, 10), "max-file": "2",
		}}
	}
	switch {
	case spec.NetworkOf != "":
		host.NetworkMode = container.NetworkMode("container:" + spec.NetworkOf)
	case spec.Network == "":
		host.NetworkMode = "none"
	}
	if spec.HostCgroups {
		host.CgroupnsMode = container.CgroupnsModeHost
	}
	if spec.PidsLimit > 0 {
		limit := spec.PidsLimit
		host.PidsLimit = &limit
	}
	if spec.Init {
		on := true
		host.Init = &on
	}
	for _, dns := range spec.DNS {
		if a, err := netip.ParseAddr(dns); err == nil {
			host.DNS = append(host.DNS, a)
		}
	}
	for _, mt := range spec.Mounts {
		host.Mounts = append(host.Mounts, toMount(mt))
	}
	var netCfg *network.NetworkingConfig
	if spec.Network != "" {
		es := &network.EndpointSettings{Aliases: spec.Endpoint.Aliases}
		if spec.Endpoint.Addr.IsValid() {
			es.IPAMConfig = &network.EndpointIPAMConfig{IPv4Address: spec.Endpoint.Addr}
		}
		netCfg = &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{spec.Network: es}}
	}
	return cfg, host, netCfg
}

// logConfigFor fits a bounded log to the engine's default driver. An administrator who set another one than Docker's
// reads the logs there, and only the two that write files of their own on the host take a size.
func logConfigFor(driver string, bounded container.LogConfig) container.LogConfig {
	switch {
	case bounded.Type == "", driver == "", driver == "json-file":
		return bounded
	case driver == "local":
		bounded.Type = driver
		return bounded
	}
	return container.LogConfig{}
}

func toMount(m Mount) mount.Mount {
	if m.Tmpfs {
		opts := &mount.TmpfsOptions{SizeBytes: m.TmpfsSize, Mode: os.FileMode(m.TmpfsMode)}
		return mount.Mount{Type: mount.TypeTmpfs, Target: m.Target, TmpfsOptions: opts}
	}
	out := mount.Mount{Type: mount.TypeVolume, Source: m.Volume, Target: m.Target, ReadOnly: m.ReadOnly}
	out.VolumeOptions = &mount.VolumeOptions{NoCopy: false, Subpath: m.Subpath}
	if m.Volume == "" && m.Size > 0 {
		out.VolumeOptions.DriverConfig = &mount.Driver{Name: "local", Options: map[string]string{"size": strconv.FormatInt(m.Size, 10)}}
	}
	return out
}

func (m *Moby) CreateContainer(ctx context.Context, spec ContainerSpec) (string, error) {
	cfg, host, netCfg := containerConfigs(spec)
	if driver := m.logDriver.Load(); driver != nil {
		host.LogConfig = logConfigFor(*driver, host.LogConfig)
	}
	res, err := m.cli.ContainerCreate(ctx, client.ContainerCreateOptions{Config: cfg, HostConfig: host, NetworkingConfig: netCfg, Name: spec.Name})
	if err != nil {
		return "", mapErr(err)
	}
	return res.ID, nil
}

func (m *Moby) StartContainer(ctx context.Context, id string) error {
	_, err := m.cli.ContainerStart(ctx, id, client.ContainerStartOptions{})
	return mapErr(err)
}

func (m *Moby) StopContainer(ctx context.Context, id string, timeout time.Duration) error {
	secs := int(timeout / time.Second)
	_, err := m.cli.ContainerStop(ctx, id, client.ContainerStopOptions{Timeout: &secs})
	if err != nil && cerrdefs.IsNotModified(err) {
		return nil
	}
	return mapErr(err)
}

func (m *Moby) RemoveContainer(ctx context.Context, id string) error {
	_, err := m.cli.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	return mapErr(err)
}

func (m *Moby) InspectContainer(ctx context.Context, id string) (ContainerInfo, error) {
	res, err := m.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return ContainerInfo{}, mapErr(err)
	}
	c := res.Container
	info := ContainerInfo{ID: c.ID, Name: strings.TrimPrefix(c.Name, "/"), Addrs: map[string]netip.Addr{}}
	if c.Config != nil {
		info.Labels, info.Env, info.User = c.Config.Labels, c.Config.Env, c.Config.User
	}
	if s := c.State; s != nil {
		info.Status, info.Running, info.ExitCode, info.OOMKilled, info.Error = string(s.Status), s.Running, s.ExitCode, s.OOMKilled, s.Error
		info.StartedAt = parseTime(s.StartedAt)
		if s.Health != nil {
			info.Health = string(s.Health.Status)
		}
	}
	info.CreatedAt = parseTime(c.Created)
	if c.HostConfig != nil {
		info.Memory, info.MemoryReservation = c.HostConfig.Memory, c.HostConfig.MemoryReservation
	}
	if c.NetworkSettings != nil {
		for name, ep := range c.NetworkSettings.Networks {
			if ep != nil && ep.IPAddress.IsValid() {
				info.Addrs[name] = ep.IPAddress
			}
		}
	}
	for _, mp := range c.Mounts {
		if mp.Type == mount.TypeVolume {
			info.Mounts = append(info.Mounts, Mount{Volume: mp.Name, Target: mp.Destination, ReadOnly: !mp.RW})
		}
	}
	return info, nil
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func (m *Moby) ListContainers(ctx context.Context, labels map[string]string) ([]ContainerInfo, error) {
	res, err := m.cli.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: labelFilters(labels)})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]ContainerInfo, 0, len(res.Items))
	for _, s := range res.Items {
		info := ContainerInfo{
			ID: s.ID, Labels: s.Labels, Status: string(s.State), Running: s.State == container.StateRunning,
			Addrs: map[string]netip.Addr{}, CreatedAt: time.Unix(s.Created, 0),
		}
		if len(s.Names) > 0 {
			info.Name = strings.TrimPrefix(s.Names[0], "/")
		}
		if s.Health != nil {
			info.Health = string(s.Health.Status)
		}
		if s.NetworkSettings != nil {
			for name, ep := range s.NetworkSettings.Networks {
				if ep != nil && ep.IPAddress.IsValid() {
					info.Addrs[name] = ep.IPAddress
				}
			}
		}
		for _, mp := range s.Mounts {
			if mp.Type == mount.TypeVolume {
				info.Mounts = append(info.Mounts, Mount{Volume: mp.Name, Target: mp.Destination, ReadOnly: !mp.RW})
			}
		}
		out = append(out, info)
	}
	return out, nil
}

func (m *Moby) UpdateContainer(ctx context.Context, id string, r Resources) error {
	_, err := m.cli.ContainerUpdate(ctx, id, client.ContainerUpdateOptions{
		Resources: &container.Resources{Memory: r.Memory, MemoryReservation: r.MemoryReservation},
	})
	switch {
	case err == nil:
		return nil
	case cerrdefs.IsInvalidArgument(err), cerrdefs.IsNotImplemented(err), cerrdefs.IsPermissionDenied(err), cerrdefs.IsFailedPrecondition(err):
		return fmt.Errorf("%w: %w", ErrResizeRefused, err)
	}
	return mapErr(err)
}

// RunOnce implements Engine. A container with no network gets none.
func (m *Moby) RunOnce(ctx context.Context, spec ContainerSpec) (RunResult, error) {
	spec.Remove = false
	id, err := m.CreateContainer(ctx, spec)
	if err != nil {
		return RunResult{}, err
	}
	defer func() { _ = m.RemoveContainer(context.WithoutCancel(ctx), id) }()
	waiter := m.cli.ContainerWait(ctx, id, client.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	if err = m.StartContainer(ctx, id); err != nil {
		return RunResult{}, err
	}
	var code int
	select {
	case resp := <-waiter.Result:
		code = int(resp.StatusCode)
	case err = <-waiter.Error:
		return RunResult{}, mapErr(err)
	case <-ctx.Done():
		return RunResult{}, ctx.Err()
	}
	logs, err := m.cli.ContainerLogs(ctx, id, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true})
	if err != nil {
		return RunResult{ExitCode: code}, nil
	}
	defer func() { _ = logs.Close() }()
	var out tail
	if _, err = stdcopy.StdCopy(&out, &out, logs); err != nil && !errors.Is(err, context.Canceled) {
		return RunResult{ExitCode: code, Output: out.String()}, nil
	}
	return RunResult{ExitCode: code, Output: out.String()}, nil
}

// tail keeps the last maxRunOutput bytes that are written to it.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	n := len(p)
	p = p[max(0, n-maxRunOutput):]
	if over := len(t.b) + len(p) - maxRunOutput; over > 0 {
		t.b = append(t.b[:0], t.b[over:]...)
	}
	t.b = append(t.b, p...)
	return n, nil
}

func (t *tail) String() string { return string(t.b) }

var (
	_ Engine          = (*Moby)(nil)
	_ VolumeLister    = (*Moby)(nil)
	_ ImageIdentifier = (*Moby)(nil)
)

// ImageID implements ImageIdentifier.
func (m *Moby) ImageID(ctx context.Context, ref string) (string, error) {
	res, err := m.cli.ImageInspect(ctx, ref)
	if err != nil {
		return "", mapErr(err)
	}
	return res.ID, nil
}

// EnsureImage implements Engine.
func (m *Moby) EnsureImage(ctx context.Context, ref string, auths ...string) error {
	if _, err := m.cli.ImageInspect(ctx, ref); err == nil {
		return nil
	} else if !cerrdefs.IsNotFound(err) {
		return mapErr(err)
	}
	if len(auths) == 0 {
		auths = []string{""}
	}
	var err error
	for _, auth := range auths {
		if err = m.pull(ctx, ref, auth); err == nil {
			return nil
		}
	}
	return fmt.Errorf("pull %s: %w", ref, err)
}

// pull pulls ref with one encoded credential, or anonymously for "".
func (m *Moby) pull(ctx context.Context, ref, auth string) error {
	res, err := m.cli.ImagePull(ctx, ref, client.ImagePullOptions{RegistryAuth: auth})
	if err != nil {
		return err
	}
	return res.Wait(ctx)
}
