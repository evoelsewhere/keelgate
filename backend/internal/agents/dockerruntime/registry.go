package dockerruntime

import (
	"context"
	"errors"
	"net/netip"
	"time"
)

// Kind is the role of a runtime instance.
type Kind string

// Instance kinds, as the runtime_instances table stores them.
const (
	// KindPool is an unbound session-manager.
	KindPool Kind = "pool"
	// KindAgent is a session-manager bound to an agent type.
	KindAgent Kind = "agent"
	// KindSandbox is a per-run sandbox.
	KindSandbox Kind = "sandbox"
)

// State is where an instance is in its life.
type State string

// Instance states, as the runtime_instances table stores them.
const (
	StateCreating State = "creating"
	StateReady    State = "ready"
	StateBound    State = "bound"
	StateDraining State = "draining"
	StateLost     State = "lost"
)

// Record is one row of the instance registry: a container and what it is bound to.
type Record struct {
	// ID is the engine's container id.
	ID          string
	TenantID    string
	Kind        Kind
	AgentTypeID string
	RunID       string
	Addr        netip.Addr
	State       State
	// Generation grows on every bind, so a cache of the record knows it is stale.
	Generation int64
	// ConfigHash is the agent configuration a bound instance was bound with.
	ConfigHash string
	// DrainUntil is when a draining instance's grace ends. Zero on any other.
	DrainUntil time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Registry errors.
var (
	// ErrAddrTaken refuses a record whose address another live record of the tenant holds.
	ErrAddrTaken = errors.New("address already registered for the tenant")
	// ErrNoRecord reports an instance the registry does not hold.
	ErrNoRecord = errors.New("no such instance in the registry")
	// ErrNoPoolInstance reports a tenant pool with no ready instance to bind.
	ErrNoPoolInstance = errors.New("no ready pool instance to bind")
)

// Registry is the controller's own table of runtime instances. The enforcement proxy reads it through
// keelgate-agents to attribute a source address to a tenant, an agent type and a run.
//
// BindPool and Delete publish the change event in the transaction that writes the row, so a cache that
// invalidates on the event never reads a row older than the event.
type Registry interface {
	// Insert records a new instance. It returns ErrAddrTaken when the address is held.
	Insert(ctx context.Context, r Record) error
	// SetState sets an instance's state. It returns ErrNoRecord for an unknown id.
	SetState(ctx context.Context, id string, state State) error
	// Drain makes an instance draining, with the time its grace ends. It returns ErrNoRecord for an unknown id.
	Drain(ctx context.Context, id string, until time.Time) error
	// BindPool takes the oldest ready pool instance of the tenant, makes it an agent instance bound to the
	// agent type, grows its generation and publishes the bind. Concurrent callers never take one instance.
	// It returns ErrNoPoolInstance when the tenant holds none.
	BindPool(ctx context.Context, tenantID, agentTypeID, configHash string) (Record, error)
	// Get returns one instance, or ErrNoRecord.
	Get(ctx context.Context, id string) (Record, error)
	// List returns the tenant's instances that are not lost, oldest first.
	List(ctx context.Context, tenantID string) ([]Record, error)
	// ListAll returns every instance that is not lost, oldest first.
	ListAll(ctx context.Context) ([]Record, error)
	// Delete removes an instance's row and publishes the removal. A missing row is not an error.
	Delete(ctx context.Context, id string) error

	// UseToolVolume forgets since when the tool volume is unused. It waits for a RemoveToolVolume of the volume.
	UseToolVolume(ctx context.Context, volume string) error
	// UnusedToolVolumes records the volumes as unused, from now for those that were not yet, and forgets every other. It
	// returns those unused since before or longer.
	UnusedToolVolumes(ctx context.Context, volumes []string, now, before time.Time) ([]string, error)
	// RemoveToolVolume calls remove when the volume is still recorded as unused since before or longer, and forgets the
	// volume when that succeeds. No UseToolVolume of the volume returns meanwhile, in any process.
	RemoveToolVolume(ctx context.Context, volume string, before time.Time, remove func(context.Context) error) error
}
