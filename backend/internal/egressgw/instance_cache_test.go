package egressgw

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
)

var testAddr = netip.MustParseAddr("10.7.0.4")

func boundInstance(generation int64) agentsclient.Instance {
	return agentsclient.Instance{
		ID: "c1", TenantID: "acme", Kind: agentsclient.InstanceKindAgent, AgentTypeID: "at-1",
		Addr: testAddr.String(), State: agentsclient.InstanceStateBound, Generation: generation,
	}
}

type scriptedLookup struct {
	mu    sync.Mutex
	inst  agentsclient.Instance
	err   error
	calls int
}

func (s *scriptedLookup) LookupInstance(context.Context, string, netip.Addr) (agentsclient.Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	return s.inst, s.err
}

func (s *scriptedLookup) set(inst agentsclient.Instance, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inst, s.err = inst, err
}

func (s *scriptedLookup) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func TestInstanceCache_CachesAUsableInstance(t *testing.T) {
	lookup := &scriptedLookup{inst: boundInstance(1)}
	cache := NewInstanceCache(lookup, time.Minute, quietLogger())

	for range 3 {
		inst, err := cache.Lookup(context.Background(), "acme", testAddr)
		if err != nil || inst.Generation != 1 {
			t.Fatalf("Lookup = %+v, %v", inst, err)
		}
	}
	if lookup.callCount() != 1 {
		t.Errorf("registry asked %d times, want 1", lookup.callCount())
	}
}

func change(op, tenant, id, addr string, generation int64) []byte {
	raw, _ := json.Marshal(instanceChange{Op: op, ID: id, TenantID: tenant, Addr: addr, Generation: generation})
	return raw
}

// A bind bumps the generation, and the change makes the next request see it at once.
func TestInstanceCache_BoundChangeInvalidatesByAddress(t *testing.T) {
	lookup := &scriptedLookup{inst: boundInstance(1)}
	cache := NewInstanceCache(lookup, time.Minute, quietLogger())
	if _, err := cache.Lookup(context.Background(), "acme", testAddr); err != nil {
		t.Fatal(err)
	}

	lookup.set(boundInstance(2), nil)
	InstanceChangeHandler(cache, quietLogger())(change("bound", "acme", "c1", testAddr.String(), 2))
	inst, err := cache.Lookup(context.Background(), "acme", testAddr)
	if err != nil || inst.Generation != 2 {
		t.Fatalf("Lookup after the bound change = %+v, %v; want generation 2", inst, err)
	}
}

func TestInstanceCache_RemovedAndLostChangesInvalidate(t *testing.T) {
	for _, op := range []string{"removed", "lost"} {
		t.Run(op, func(t *testing.T) {
			lookup := &scriptedLookup{inst: boundInstance(1)}
			cache := NewInstanceCache(lookup, time.Minute, quietLogger())
			if _, err := cache.Lookup(context.Background(), "acme", testAddr); err != nil {
				t.Fatal(err)
			}

			lookup.set(agentsclient.Instance{}, agentsclient.ErrInstanceNotFound)
			InstanceChangeHandler(cache, quietLogger())(change(op, "acme", "c1", testAddr.String(), 2))
			if _, err := cache.Lookup(context.Background(), "acme", testAddr); !errors.Is(err, agentsclient.ErrInstanceNotFound) {
				t.Fatalf("Lookup after %s: err = %v, want ErrInstanceNotFound", op, err)
			}
		})
	}
}

type recordingInvalidator struct {
	mu   sync.Mutex
	seen []string
}

func (r *recordingInvalidator) InvalidateInstance(tenant, id string) {
	r.mu.Lock()
	r.seen = append(r.seen, tenant+"/"+id)
	r.mu.Unlock()
}

func TestInstanceChangeHandler_TellsTheOtherCaches(t *testing.T) {
	cache := NewInstanceCache(&scriptedLookup{}, time.Minute, quietLogger())
	rec := &recordingInvalidator{}
	InstanceChangeHandler(cache, quietLogger(), rec)(change("bound", "acme", "c1", testAddr.String(), 3))
	if len(rec.seen) != 1 || rec.seen[0] != "acme/c1" {
		t.Errorf("invalidator saw %v", rec.seen)
	}
}

func TestInstanceChangeHandler_IgnoresWhatItCannotApply(t *testing.T) {
	lookup := &scriptedLookup{inst: boundInstance(1)}
	cache := NewInstanceCache(lookup, time.Minute, quietLogger())
	if _, err := cache.Lookup(context.Background(), "acme", testAddr); err != nil {
		t.Fatal(err)
	}
	rec := &recordingInvalidator{}
	apply := InstanceChangeHandler(cache, quietLogger(), rec)

	for _, payload := range [][]byte{
		change("created", "acme", "c1", testAddr.String(), 1), // an op the proxy does not act on
		change("bound", "", "c1", testAddr.String(), 1),       // no tenant
		[]byte(`not json`),
	} {
		apply(payload)
	}
	if cache.Len() != 1 || len(rec.seen) != 0 {
		t.Errorf("cached %d, invalidated %v; want the entry kept and nothing invalidated", cache.Len(), rec.seen)
	}

	// Another tenant's instance at the same address leaves this tenant's entry alone.
	apply(change("bound", "globex", "c1", testAddr.String(), 1))
	if cache.Len() != 1 {
		t.Errorf("an acme entry was dropped by a globex change")
	}
}

// The max age heals a missed event.
func TestInstanceCache_MaxAgeExpiresAnEntry(t *testing.T) {
	lookup := &scriptedLookup{inst: boundInstance(1)}
	cache := NewInstanceCache(lookup, time.Minute, quietLogger())
	now := time.Now()
	cache.now = func() time.Time { return now }
	if _, err := cache.Lookup(context.Background(), "acme", testAddr); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	lookup.set(boundInstance(2), nil)
	if inst, _ := cache.Lookup(context.Background(), "acme", testAddr); inst.Generation != 2 {
		t.Errorf("generation %d after the max age, want 2", inst.Generation)
	}
}

// An address that is unknown or unusable is asked about every time: it is never remembered as allowed.
func TestInstanceCache_DoesNotCacheUnknownOrUnusable(t *testing.T) {
	lookup := &scriptedLookup{err: agentsclient.ErrInstanceNotFound}
	cache := NewInstanceCache(lookup, time.Minute, quietLogger())
	for range 2 {
		if _, err := cache.Lookup(context.Background(), "acme", testAddr); !errors.Is(err, agentsclient.ErrInstanceNotFound) {
			t.Fatalf("err = %v", err)
		}
	}
	if lookup.callCount() != 2 || cache.Len() != 0 {
		t.Errorf("calls %d, cached %d", lookup.callCount(), cache.Len())
	}

	creating := boundInstance(1)
	creating.State = agentsclient.InstanceStateCreating
	lookup.set(creating, nil)
	if _, err := cache.Lookup(context.Background(), "acme", testAddr); err != nil {
		t.Fatal(err)
	}
	// A freshly created container becomes usable at once: the next lookup sees it.
	lookup.set(boundInstance(1), nil)
	inst, err := cache.Lookup(context.Background(), "acme", testAddr)
	if err != nil || inst.State != agentsclient.InstanceStateBound {
		t.Fatalf("Lookup = %+v, %v", inst, err)
	}
}

func TestInstanceCache_ConcurrentMissesShareOneCall(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	lookup := lookupFunc(func(context.Context, string, netip.Addr) (agentsclient.Instance, error) {
		calls.Add(1)
		<-release
		return boundInstance(1), nil
	})
	cache := NewInstanceCache(lookup, time.Minute, quietLogger())

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := cache.Lookup(context.Background(), "acme", testAddr); err != nil {
				t.Errorf("Lookup: %v", err)
			}
		})
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Errorf("registry asked %d times, want 1", calls.Load())
	}
}

type lookupFunc func(context.Context, string, netip.Addr) (agentsclient.Instance, error)

func (f lookupFunc) LookupInstance(ctx context.Context, tenant string, addr netip.Addr) (agentsclient.Instance, error) {
	return f(ctx, tenant, addr)
}

// fakeBus is a pub/sub channel the test publishes to. Closing a subscription's
// messages simulates a dropped connection.
type fakeBus struct {
	mu       sync.Mutex
	subs     []chan []byte
	channels []string
}

func (b *fakeBus) subscribe(_ context.Context, channel string) (<-chan []byte, func(), error) {
	ch := make(chan []byte, 8)
	b.mu.Lock()
	b.subs = append(b.subs, ch)
	b.channels = append(b.channels, channel)
	b.mu.Unlock()
	return ch, func() {}, nil
}

func (b *fakeBus) subscriptions() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs)
}

func (b *fakeBus) publish(i int, payload []byte) {
	b.mu.Lock()
	ch := b.subs[i]
	b.mu.Unlock()
	ch <- payload
}

func (b *fakeBus) drop(i int) {
	b.mu.Lock()
	ch := b.subs[i]
	b.mu.Unlock()
	close(ch)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWatchInstanceChanges_AppliesChangesAndFlushesWhenTheFeedDrops(t *testing.T) {
	lookup := &scriptedLookup{inst: boundInstance(1)}
	cache := NewInstanceCache(lookup, time.Minute, quietLogger())
	if _, err := cache.Lookup(context.Background(), "acme", testAddr); err != nil {
		t.Fatal(err)
	}
	bus := &fakeBus{}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { WatchInstanceChanges(ctx, bus.subscribe, cache, quietLogger()); close(done) }()
	waitFor(t, "the first subscription", func() bool { return bus.subscriptions() == 1 })
	if bus.channels[0] != agentsclient.RuntimeInstancesChannel {
		t.Errorf("subscribed to %q, want %q", bus.channels[0], agentsclient.RuntimeInstancesChannel)
	}

	bus.publish(0, change("bound", "acme", "c1", testAddr.String(), 2))
	waitFor(t, "the bound change to invalidate", func() bool { return cache.Len() == 0 })

	// Fill the cache again, then drop the feed: changes may be missed while it is down.
	if _, err := cache.Lookup(context.Background(), "acme", testAddr); err != nil {
		t.Fatal(err)
	}
	bus.drop(0)
	waitFor(t, "the cache to be flushed", func() bool { return cache.Len() == 0 })
	waitFor(t, "the resubscription", func() bool { return bus.subscriptions() == 2 })

	cancel()
	bus.drop(1)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the watcher did not stop")
	}
}

func TestWatchInstanceChanges_StopsWhenContextEnds(t *testing.T) {
	cache := NewInstanceCache(&scriptedLookup{}, time.Minute, quietLogger())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		WatchInstanceChanges(ctx, func(context.Context, string) (<-chan []byte, func(), error) {
			return nil, nil, errors.New("redis down")
		}, cache, quietLogger())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the watcher did not stop")
	}
}

// heldLookup holds its first answer until release is closed. That answer is the
// container that had the address before it changed hands.
type heldLookup struct {
	entered, release chan struct{}
	calls            atomic.Int32
}

func (h *heldLookup) LookupInstance(context.Context, string, netip.Addr) (agentsclient.Instance, error) {
	inst := boundInstance(1)
	if h.calls.Add(1) == 1 {
		close(h.entered)
		<-h.release
		return inst, nil
	}
	inst.ID = "c2"
	return inst, nil
}

func TestInstanceCache_AnAddressThatChangesHandsDuringALookup(t *testing.T) {
	lookup := &heldLookup{entered: make(chan struct{}), release: make(chan struct{})}
	cache := NewInstanceCache(lookup, time.Minute, quietLogger())
	first := make(chan struct{})
	go func() {
		defer close(first)
		_, _ = cache.Lookup(context.Background(), "acme", testAddr)
	}()
	<-lookup.entered

	apply := InstanceChangeHandler(cache, quietLogger())
	apply(change("removed", "acme", "c1", testAddr.String(), 1))
	apply(change("bound", "acme", "c2", testAddr.String(), 1))

	// A request of the new container must not join the lookup that is in flight.
	next := make(chan string, 1)
	go func() {
		inst, _ := cache.Lookup(context.Background(), "acme", testAddr)
		next <- inst.ID
	}()
	select {
	case id := <-next:
		if id != "c2" {
			t.Errorf("the request after the change is attributed to %s", id)
		}
	case <-time.After(2 * time.Second):
		t.Error("the request after the change waits for the lookup made before it")
	}

	close(lookup.release)
	<-first
	if inst, err := cache.Lookup(context.Background(), "acme", testAddr); err != nil || inst.ID != "c2" {
		t.Errorf("after the old lookup answered, requests are attributed to %q (%v)", inst.ID, err)
	}
}
