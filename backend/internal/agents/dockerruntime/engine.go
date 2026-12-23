// Package dockerruntime runs keelgate's agent workloads as containers on one host
// through the Docker Engine API (docs/adr/2026-12-15-docker-runtime.md). Docker Engine,
// Docker Desktop and rootless Podman all serve that API, so one driver covers them.
//
// The package knows nothing about agent types or runs. The agents package describes a
// workload with the types here and the driver creates, binds, resizes and removes the
// containers, keeps one internal network per tenant, and records every instance in a
// Registry so the enforcement proxy can attribute a source address to a run.
package dockerruntime

import (
	"context"
	"errors"
	"net/netip"
	"time"
)

// Engine errors a Docker client adapter maps its API errors to.
var (
	// ErrNotFound reports a container, network or volume that does not exist.
	ErrNotFound = errors.New("not found in the engine")
	// ErrExists reports a name the engine already holds.
	ErrExists = errors.New("already exists in the engine")
	// ErrAddrInUse reports a static address another endpoint holds.
	ErrAddrInUse = errors.New("address in use on the network")
)

// Labels the driver puts on every container, network and volume it creates. The
// engine cannot change a container's labels, so a label holds only what is true for
// the instance's whole life. The binding to an agent lives in the registry.
const (
	LabelManaged = "keelgate.managed"
	LabelTenant  = "keelgate.tenant"
	LabelKind    = "keelgate.kind"
	LabelAgent   = "keelgate.agent"
	LabelRun     = "keelgate.run"
	// LabelTemplate holds the hash of the pool template a session-manager container was created from.
	LabelTemplate = "keelgate.template"
	// LabelMemory is the container's hard memory limit in bytes. The host budget is the sum of it.
	LabelMemory = "keelgate.memory"
)

// Engine is what the driver asks of the container engine. The moby adapter implements it
// on the Docker Engine API, and the tests implement it with a fake.
type Engine interface {
	// Info reports the engine's version and the host's cgroup setup.
	Info(ctx context.Context) (EngineInfo, error)

	// EnsureNetwork creates the network when it does not exist and returns it either way.
	EnsureNetwork(ctx context.Context, spec NetworkSpec) (Network, error)
	// ListNetworks lists the networks that carry every given label.
	ListNetworks(ctx context.Context, labels map[string]string) ([]Network, error)
	// ConnectNetwork attaches a container to a network at a static address. An existing attachment is not an error.
	ConnectNetwork(ctx context.Context, network, container string, ep Endpoint) error
	// DisconnectNetwork detaches a container from a network. A container that is not attached is not an error.
	DisconnectNetwork(ctx context.Context, network, container string) error
	RemoveNetwork(ctx context.Context, name string) error

	// EnsureVolume creates the volume when it does not exist. A size above zero limits it to that many bytes, and fails on
	// an engine that cannot limit a volume.
	EnsureVolume(ctx context.Context, name string, labels map[string]string, size int64) error
	RemoveVolume(ctx context.Context, name string) error

	// EnsureImage pulls the image when the engine does not hold it. A held image costs one inspect and no pull, so binding
	// and replacing a pool container needs no pull. auths are encoded registry credentials, tried in order. Without one the
	// pull is anonymous.
	EnsureImage(ctx context.Context, ref string, auths ...string) error

	// CreateContainer creates a container and does not start it.
	CreateContainer(ctx context.Context, spec ContainerSpec) (string, error)
	StartContainer(ctx context.Context, id string) error
	StopContainer(ctx context.Context, id string, timeout time.Duration) error
	// RemoveContainer removes the container, force-killing a running one. It removes the
	// anonymous volumes of the container, never the named ones.
	RemoveContainer(ctx context.Context, id string) error
	// InspectContainer returns the container named by id or by name.
	InspectContainer(ctx context.Context, id string) (ContainerInfo, error)
	// ListContainers lists every container, running or not, that carries every given label.
	ListContainers(ctx context.Context, labels map[string]string) ([]ContainerInfo, error)
	// UpdateContainer changes the resources of a running container in place.
	UpdateContainer(ctx context.Context, id string, r Resources) error
	// RunOnce creates, starts and waits for a throwaway container, then removes it. It returns the exit code
	// and the end of what the container wrote to its output, at most maxRunOutput bytes.
	RunOnce(ctx context.Context, spec ContainerSpec) (RunResult, error)
}

// EngineInfo is what the preflight reads of the engine.
type EngineInfo struct {
	// APIVersion is the Docker API version the engine serves, such as "1.47".
	APIVersion string
	// CgroupVersion is "2" or "1".
	CgroupVersion string
	// Rootless reports a rootless daemon.
	Rootless bool
	// CgroupControllers lists the controllers the daemon may use, when the engine reports them.
	// Rootless engines report only the delegated ones.
	CgroupControllers []string
	// Name is the engine's own name and version, for messages: "Docker Engine 28.1.0", "Podman 5.2.0".
	Name string
	// MemTotal is the host memory in bytes, zero when unreported.
	MemTotal int64
	// NCPU is the number of CPUs the engine may use, zero when unreported.
	NCPU int
}

// NetworkSpec describes one tenant network.
type NetworkSpec struct {
	Name     string
	Subnet   netip.Prefix
	Gateway  netip.Addr
	Internal bool
	Labels   map[string]string
}

// Network is a network and what the driver needs to place containers on it.
type Network struct {
	ID       string
	Name     string
	Subnet   netip.Prefix
	Internal bool
	Labels   map[string]string
}

// Endpoint is one attachment of a container to a network.
type Endpoint struct {
	Addr    netip.Addr
	Aliases []string
}

// Mount is a volume or a tmpfs mounted into a container. A mount with neither a volume nor Tmpfs is an anonymous
// volume, which goes with its container.
type Mount struct {
	// Volume names a named volume. Empty with Tmpfs set makes a tmpfs.
	Volume string
	// Subpath mounts one directory of the volume. The engine needs it to exist.
	Subpath  string
	Target   string
	ReadOnly bool
	Tmpfs    bool
	// TmpfsSize caps a tmpfs in bytes. Zero leaves the engine default.
	TmpfsSize int64
	// TmpfsMode is the permission of a tmpfs, such as 0o1777.
	TmpfsMode uint32
	// Size limits an anonymous volume in bytes. Only an engine that can limit a volume takes it. Zero is no limit.
	Size int64
}

// Resources are the limits a container can change in place.
type Resources struct {
	// Memory is the hard limit in bytes. Zero leaves it as it is.
	Memory int64
	// MemoryReservation is the soft limit in bytes. Zero leaves it as it is.
	MemoryReservation int64
}

// Healthcheck is a container's health probe.
type Healthcheck struct {
	// Test is the command, in exec form, that exits zero when the container is healthy.
	Test     []string
	Interval time.Duration
	Timeout  time.Duration
	Retries  int
	// StartPeriod is how long the container may take to start before a failure counts.
	StartPeriod time.Duration
}

// ContainerSpec is one container to create.
type ContainerSpec struct {
	Name       string
	Image      string
	Command    []string
	Entrypoint []string
	Env        []string
	Labels     map[string]string
	User       string
	WorkingDir string

	// NetworkOf is the id of a container whose network namespace the container joins. Network, Endpoint and DNS are
	// then left empty.
	NetworkOf string
	// Network is the one network the container joins, at Endpoint.
	Network  string
	Endpoint Endpoint
	// DNS replaces the resolvers of the container. Empty keeps the engine's.
	DNS []string

	Mounts []Mount

	Memory            int64
	MemoryReservation int64
	NanoCPUs          int64
	PidsLimit         int64

	// Hardening baseline (docs/adr/2026-12-15-docker-runtime.md, Decision 1).
	ReadOnlyRootfs bool
	CapDrop        []string
	CapAdd         []string
	// SecurityOpt carries "no-new-privileges" and any seccomp profile choice.
	SecurityOpt []string
	// Init runs a minimal init as PID 1 to reap children.
	Init bool

	// LogBytes bounds the log the engine keeps of the container's output on the host. Zero leaves the engine's own setting.
	LogBytes int64

	Healthcheck *Healthcheck
	// StopTimeout is how long the engine waits after SIGTERM before it kills the container.
	StopTimeout time.Duration
	// HostCgroups gives the container the host's cgroup namespace, so it sees, read-only, the figures of every
	// container. Only the throwaway container that measures a sandbox sets it.
	HostCgroups bool
	// Remove asks the engine to remove the container when it exits. RunOnce sets it.
	Remove bool
}

// ContainerInfo is what the driver reads of a container.
type ContainerInfo struct {
	ID     string
	Name   string
	Labels map[string]string
	Env    []string
	// Status is the engine's state: created, running, paused, restarting, removing, exited or dead.
	Status   string
	Running  bool
	ExitCode int
	// OOMKilled reports that the kernel killed the container for running out of memory.
	OOMKilled bool
	// Health is "" without a healthcheck, else starting, healthy or unhealthy.
	Health string
	// Addrs maps each network name to the container's address on it.
	Addrs             map[string]netip.Addr
	Memory            int64
	MemoryReservation int64
	CreatedAt         time.Time
	StartedAt         time.Time
	// Mounts lists the named volumes mounted, by source and target.
	Mounts []Mount
	// Error is the engine's last start error, when it reports one.
	Error string
	// User is the "uid:gid" the container runs as.
	User string
}

// maxRunOutput bounds the output that is kept of a RunOnce container, which may work on files nobody here wrote.
const maxRunOutput = 64 << 10

// RunResult is the outcome of a RunOnce container.
type RunResult struct {
	ExitCode int
	Output   string
}

// ImageIdentifier resolves an image reference to the id of the image the engine holds for it. The driver uses it to see
// that a tag moved to another image. Without it only a changed reference replaces the containers.
type ImageIdentifier interface {
	ImageID(ctx context.Context, ref string) (string, error)
}

// VolumeLister lists the volumes that carry every given label. The driver uses it to remove the volumes
// a crash left without a container. A fake or an adapter without it leaves them in place.
type VolumeLister interface {
	ListVolumes(ctx context.Context, labels map[string]string) ([]string, error)
}
