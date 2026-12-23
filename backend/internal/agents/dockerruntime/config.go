package dockerruntime

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// Config holds what the driver needs that the agent type and the run do not decide.
type Config struct {
	// NetworkPrefix is prepended to a tenant ID to name the tenant's internal network, such as "keelgate-t-".
	NetworkPrefix string
	// SubnetPool is the range the tenant networks take their subnets from, each of SubnetBits bits.
	SubnetPool netip.Prefix
	SubnetBits int
	// Control lists the control-plane containers every tenant network attaches: keelgate-agents itself,
	// which calls each session-manager, and the enforcement proxy, which stands behind the platform aliases.
	Control []ControlAttachment

	// SessionManager sizes and configures the pool and agent containers.
	SessionManager Workload
	// SandboxGRPCPort is the port sandbox-exec serves on.
	SandboxGRPCPort int
	// SandboxReadyWait bounds the wait for a sandbox to serve. Zero uses DefaultSandboxReadyWait.
	SandboxReadyWait time.Duration

	// PoolSize is how many idle session-managers each tenant keeps ready.
	PoolSize int
	// PoolReadyWait bounds the wait for a new pool container to serve. Zero uses DefaultPoolReadyWait.
	PoolReadyWait time.Duration
	// HostMemoryBudget is the most memory, in bytes of hard limits, that the runtime's containers may hold at
	// once. Zero means no budget.
	HostMemoryBudget int64
	// AutoHostMemoryBudget takes the budget from the engine's memory (AutoBudget) in place of HostMemoryBudget.
	AutoHostMemoryBudget bool
	// DrainGrace is how long a removed session-manager may take to end its runs before the engine kills it.
	DrainGrace time.Duration
	// DeleteGrace is the shorter grace of a container removed with its agent.
	DeleteGrace time.Duration

	// TenantNetworksPath is where the table of tenant networks and their subnets is written, for the enforcement proxy.
	// Empty writes none.
	TenantNetworksPath string
	// TenantCADir is where each tenant's issuing CA is created (`<tenant>.ca.crt` and `.ca.key`), a directory the enforcement
	// proxy reads and the sandboxes' CA volume shares. Empty creates none.
	TenantCADir string

	// Preflight configures the startup checks that need a throwaway container.
	Preflight PreflightConfig
}

// ControlAttachment is one control-plane container every tenant network attaches.
type ControlAttachment struct {
	// Container is the container's name or id. An empty value is skipped.
	Container string
	// Host is the address's offset in the subnet, from 2 to 9. The driver keeps 1 for the engine's gateway and
	// gives instances the addresses from InstanceBase.
	Host int
	// Aliases are the names the container answers to on the tenant network.
	Aliases []string
}

// Workload sizes the session-manager containers.
type Workload struct {
	Image string
	// Memory is the hard limit in bytes. A bound container never exceeds it.
	Memory int64
	// Reservation is the soft limit of a full-size container, and WarmReservation that of a warm one.
	Reservation     int64
	WarmReservation int64
	// NanoCPUs is the CPU limit in billionths of a CPU. Zero leaves it unlimited.
	NanoCPUs int64
	// PidsLimit caps the processes of the container. Zero leaves the engine default.
	PidsLimit int64
	// User is the non-root user and group the container runs as, "uid:gid".
	User string
	// Env is the container's environment.
	Env []string
	// LaunchEnv returns more environment, read when a container is launched. It is not part of the pool template, so a
	// change of it replaces no container. Nil adds none.
	LaunchEnv func() []string
	// Port is the port the session-manager serves on.
	Port int
	// WorkspaceRoot is where the container mounts its workspace volume.
	WorkspaceRoot string
	// TmpSize and HomeSize cap the scratch tmpfs mounts a read-only root needs.
	TmpSize  int64
	HomeSize int64
	HomeDir  string
}

// PreflightConfig configures the preflight.
type PreflightConfig struct {
	// Image runs the throwaway containers. It needs sleep and getent, and the Landlock probe command.
	Image string
	// LandlockCommand exits zero when the container's kernel can create a Landlock ruleset.
	LandlockCommand []string
	// ProbeLandlock runs in this process when Image is empty. It returns the kernel's Landlock ABI, 0 for none.
	ProbeLandlock func() int
	// RequiredLandlockABI is the lowest ABI that confines an agent. Zero accepts any ABI above zero.
	RequiredLandlockABI int
	// Skip names the checks to skip, for an engine that cannot do one of them. The names are
	// the Check constants.
	Skip []Check
}

// Defaults for the waits Config leaves at zero.
const (
	DefaultSandboxReadyWait = 240 * time.Second
	DefaultPoolReadyWait    = 120 * time.Second
	// InstanceBase is the first address offset the driver gives an instance.
	InstanceBase = 10
	// MinAPIVersion is the lowest Docker API version the driver works with. Volume subpaths need 1.45.
	MinAPIVersion = "1.45"
)

// Config errors.
var (
	errNoNetworkPrefix = errors.New("dockerruntime: network prefix is empty")
	errSubnetPool      = errors.New("dockerruntime: subnet pool must be an IPv4 prefix with room for the subnet size")
	errSessionManager  = errors.New("dockerruntime: session-manager image, memory and port are required")
	errReservation     = errors.New("dockerruntime: reservations must be positive, warm at most full, full at most the memory limit")
	errControlHost     = errors.New("dockerruntime: a control attachment's host offset must be from 2 to 9")
	errControlAlias    = errors.New("dockerruntime: an alias on the tenant network is also the name of another attached container")
)

// Validate rejects a configuration the driver cannot run with.
func (c Config) Validate() error {
	if strings.TrimSpace(c.NetworkPrefix) == "" {
		return errNoNetworkPrefix
	}
	if !c.SubnetPool.IsValid() || !c.SubnetPool.Addr().Is4() || c.SubnetBits <= c.SubnetPool.Bits() || c.SubnetBits > 28 {
		return errSubnetPool
	}
	w := c.SessionManager
	if w.Image == "" || w.Memory <= 0 || w.Port <= 0 {
		return errSessionManager
	}
	if w.Reservation <= 0 || w.WarmReservation <= 0 || w.WarmReservation > w.Reservation || w.Reservation > w.Memory {
		return errReservation
	}
	return c.validateControl()
}

// validateControl checks the containers attached to every tenant network.
func (c Config) validateControl() error {
	for _, a := range c.Control {
		if a.Container != "" && (a.Host < 2 || a.Host >= InstanceBase) {
			return fmt.Errorf("%w: %q has %d", errControlHost, a.Container, a.Host)
		}
		// The engine's DNS also answers a container's own name. A name two containers hold resolves to either one, so a
		// call meant for the proxy would sometimes reach the other container without the token the proxy adds.
		for _, b := range c.Control {
			if a.Container != b.Container && b.Container != "" && slices.Contains(a.Aliases, b.Container) {
				return fmt.Errorf("%w: %q of %q", errControlAlias, b.Container, a.Container)
			}
		}
	}
	return nil
}

func (c Config) sandboxReadyWait() time.Duration {
	if c.SandboxReadyWait > 0 {
		return c.SandboxReadyWait
	}
	return DefaultSandboxReadyWait
}

func (c Config) poolReadyWait() time.Duration {
	if c.PoolReadyWait > 0 {
		return c.PoolReadyWait
	}
	return DefaultPoolReadyWait
}
