package agents

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Every agent instance is a pool instance bound to the agent. The bind
// takes a ready pool instance out of the pool and gives it the agent's identity in the instance registry. A bound
// instance serves its agent until it is removed.

// errNoPoolInstance is the bind error of a tenant pool with no ready instance. The scaler treats it as a pool that refills
// within seconds.
var errNoPoolInstance = errors.New("no ready pool instance to bind")

// errHostFull is the bind error of a pool that cannot refill, since the host memory budget is taken. It comes with
// errNoPoolInstance.
var errHostFull = errors.New("no host memory for a pool instance")

// errNoPoolTenant is the bind error of a tenant that has no pool at all. The run start provisions the tenant.
var errNoPoolTenant = fmt.Errorf("%w: the tenant has no pool", errNoPoolInstance)

// agentInstance is what placement and the scaler read of one bound runtime instance. Name is the engine's container id,
// the instance's identity in the registry and in a run's record.
type agentInstance struct {
	ID string
	// IP is set when the instance is Ready.
	IP string
	// Ready is a running instance whose session-manager serves. A draining instance is never listed.
	Ready bool
	// Warm reports a session-manager whose memory reservation is below the full size.
	Warm bool
	// Config is the agent config hash the instance was bound with.
	Config string
	// Busy is an instance a run was placed on.
	Busy bool
	// BoundAt is when the instance was bound to the agent.
	BoundAt time.Time
}

// agentInstances is an agent's bound instances.
type agentInstances struct {
	// Live holds the instances that are not draining and have not exited, oldest first.
	Live []agentInstance
	// Finished names the instances whose container exited or is gone. The scaler removes them.
	Finished []string
	// OutOfMemory names those of Finished whose container the kernel stopped for running out of memory.
	OutOfMemory []string
	// MemoryLimitBytes is the configured session-manager memory limit, the scaler's fallback for memory.max.
	MemoryLimitBytes int64
}

// readyOf returns the Ready instances in instances, in order.
func readyOf(instances []agentInstance) []agentInstance {
	return slices.DeleteFunc(slices.Clone(instances), func(i agentInstance) bool { return !i.Ready })
}

// rolling reports a live instance bound with another agent config than config.
func (a agentInstances) rolling(config string) bool {
	return len(a.old(config)) > 0
}

// current returns the live instances bound with config, oldest first.
func (a agentInstances) current(config string) []agentInstance {
	return slices.DeleteFunc(slices.Clone(a.Live), func(i agentInstance) bool { return i.Config != config })
}

// old returns the live instances bound with another config, oldest first.
func (a agentInstances) old(config string) []agentInstance {
	return slices.DeleteFunc(slices.Clone(a.Live), func(i agentInstance) bool { return i.Config == config })
}

// agentConfigHash is a short hash of the agent's framework and model. An instance bound with another hash is rolled,
// so a framework or model change replaces the agent's instances.
func agentConfigHash(at AgentType) string {
	model := ""
	if at.ModelID != nil {
		model = *at.ModelID
	}
	sum := sha256.Sum256([]byte(string(at.Framework) + "\x00" + model))
	return hex.EncodeToString(sum[:5])
}

// readable returns the Ready instances. An instance that is not Ready has no memory reading.
func readable(instances []agentInstance) []agentInstance {
	return readyOf(instances)
}

// poolName names the pool of unbound session-managers each tenant has. It is a
// reserved agent slug.
const poolName = "session-manager-pool"
