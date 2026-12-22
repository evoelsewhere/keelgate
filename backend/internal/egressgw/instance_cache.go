package egressgw

import (
	"context"
	"encoding/json"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// defaultInstanceMaxAge bounds how long a cached registry answer is trusted
// when no bind or remove event reaches the proxy. The event normally
// invalidates first, so the bound only heals a missed event.
const defaultInstanceMaxAge = 30 * time.Second

// registryLookup is the registry read the cache makes. *agents.Client satisfies it.
type registryLookup interface {
	LookupInstance(ctx context.Context, tenant string, addr netip.Addr) (agentsclient.Instance, error)
}

type instanceKey struct {
	tenant string
	addr   netip.Addr
}

type cachedInstance struct {
	inst    agentsclient.Instance
	fetched time.Time
}

// InstanceCache caches the registry's answer for an address
// (docs/adr/2026-12-15-docker-runtime.md, Decision 3). An answer is kept for
// the instance's generation: a bind or remove event invalidates it, a miss
// queries the controller, so a freshly bound container is usable at once. Only
// an instance that may call platform services is cached. An unknown or
// unusable address is asked again every time, so it cannot be remembered as
// allowed, and concurrent lookups of one address share a single call. An answer
// to a lookup that a change overtook is not stored, and no later request joins
// that lookup.
type InstanceCache struct {
	lookup registryLookup
	maxAge time.Duration
	logger logging.Logger

	mu      sync.Mutex
	entries map[instanceKey]cachedInstance
	// changes counts the invalidations. A lookup stores its answer only when
	// none happened since it started.
	changes uint64
	flights singleflight.Group

	now func() time.Time // test seam
}

// NewInstanceCache builds the cache over the registry client. A maxAge of
// zero selects the default.
func NewInstanceCache(lookup registryLookup, maxAge time.Duration, logger logging.Logger) *InstanceCache {
	if maxAge <= 0 {
		maxAge = defaultInstanceMaxAge
	}
	return &InstanceCache{
		lookup:  lookup,
		maxAge:  maxAge,
		logger:  logger,
		entries: make(map[instanceKey]cachedInstance),
		now:     time.Now,
	}
}

// Lookup returns the instance holding addr on the tenant's network. Errors are
// the registry client's: ErrInstanceNotFound for an address no instance holds,
// anything else when the registry cannot answer.
func (c *InstanceCache) Lookup(ctx context.Context, tenant string, addr netip.Addr) (agentsclient.Instance, error) {
	key := instanceKey{tenant, addr}
	c.mu.Lock()
	hit, ok := c.entries[key]
	changes := c.changes
	c.mu.Unlock()
	if ok && c.now().Sub(hit.fetched) < c.maxAge {
		return hit.inst, nil
	}

	// The fetch must outlive the request that started it: other requests wait on the same flight.
	// The count of changes is in the flight's key, so that a request that follows
	// a change does not join a lookup made before it.
	flight := tenant + "/" + addr.String() + "/" + strconv.FormatUint(changes, 10)
	v, err, _ := c.flights.Do(flight, func() (any, error) {
		inst, lookupErr := c.lookup.LookupInstance(context.WithoutCancel(ctx), tenant, addr)
		if lookupErr != nil {
			c.mu.Lock()
			delete(c.entries, key)
			c.mu.Unlock()
			return agentsclient.Instance{}, lookupErr
		}
		c.mu.Lock()
		switch {
		case !inst.Usable():
			delete(c.entries, key)
		case c.changes == changes:
			c.entries[key] = cachedInstance{inst: inst, fetched: c.now()}
		}
		c.mu.Unlock()
		return inst, nil
	})
	if err != nil {
		return agentsclient.Instance{}, err
	}
	return v.(agentsclient.Instance), nil
}

// InvalidateInstance drops every cached answer for the instance, after it was
// bound again or removed.
func (c *InstanceCache) InvalidateInstance(tenant, instanceID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.changes++
	for k, e := range c.entries {
		if k.tenant == tenant && e.inst.ID == instanceID {
			delete(c.entries, k)
		}
	}
}

// InvalidateAddr drops the cached answer for an address.
func (c *InstanceCache) InvalidateAddr(tenant string, addr netip.Addr) {
	c.mu.Lock()
	c.changes++
	delete(c.entries, instanceKey{tenant, addr})
	c.mu.Unlock()
}

// Len reports how many addresses are cached.
func (c *InstanceCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Flush drops every cached answer, after the change feed was interrupted and
// changes may have been missed.
func (c *InstanceCache) Flush() {
	c.mu.Lock()
	c.changes++
	clear(c.entries)
	c.mu.Unlock()
}

// instanceChange is the payload of a published change.
type instanceChange struct {
	Op         string `json:"op"`
	ID         string `json:"id"`
	TenantID   string `json:"tenant_id"`
	Addr       string `json:"addr"`
	Generation int64  `json:"generation"`
}

// instanceInvalidator drops what a cache holds for an instance that was bound
// again, removed or lost: the token and delegation caches are keyed by instance.
type instanceInvalidator interface {
	InvalidateInstance(tenant, instanceID string)
}

// InstanceChangeHandler returns the function that applies one published
// change. The registry cache entry is dropped by address and tenant, and by
// instance, so the next request refetches from the service. Every invalidator is
// told the instance. A message that does not decode, or names an unknown op, is
// ignored: the cache's max age heals a missed invalidation.
func InstanceChangeHandler(cache *InstanceCache, logger logging.Logger, invalidators ...instanceInvalidator) func(payload []byte) {
	return func(payload []byte) {
		var ch instanceChange
		if err := json.Unmarshal(payload, &ch); err != nil {
			logger.Warn(context.Background(), "instance change does not decode", logging.Field{Key: "error", Value: err.Error()})
			return
		}
		switch ch.Op {
		case "bound", "removed", "lost":
		default:
			return
		}
		if ch.TenantID == "" {
			return
		}
		if addr, err := netip.ParseAddr(ch.Addr); err == nil {
			cache.InvalidateAddr(ch.TenantID, addr.Unmap())
		}
		if ch.ID != "" {
			cache.InvalidateInstance(ch.TenantID, ch.ID)
			for _, inv := range invalidators {
				inv.InvalidateInstance(ch.TenantID, ch.ID)
			}
		}
	}
}

// ChangeSubscriber opens a subscription to a pub/sub channel. The messages
// channel closes when the subscription ends, and cancel releases it.
type ChangeSubscriber func(ctx context.Context, channel string) (messages <-chan []byte, cancel func(), err error)

// resubscribeDelay is the pause before a dropped subscription is reopened.
const resubscribeDelay = 2 * time.Second

// WatchInstanceChanges applies each published instance change until ctx ends.
// When the subscription drops, changes may have been missed while it was down,
// so the registry cache is flushed before it is reopened: the cache miss
// fallback refetches from the service, and nothing stale is trusted.
func WatchInstanceChanges(ctx context.Context, subscribe ChangeSubscriber, cache *InstanceCache, logger logging.Logger, invalidators ...instanceInvalidator) {
	apply := InstanceChangeHandler(cache, logger, invalidators...)
	for ctx.Err() == nil {
		messages, cancel, err := subscribe(ctx, agentsclient.RuntimeInstancesChannel)
		if err != nil {
			logger.Warn(ctx, "instance change subscription failed", logging.Field{Key: "error", Value: err.Error()})
		} else {
			for payload := range messages {
				apply(payload)
			}
			cancel()
		}
		if ctx.Err() != nil {
			return
		}
		cache.Flush()
		select {
		case <-ctx.Done():
		case <-time.After(resubscribeDelay):
		}
	}
}
