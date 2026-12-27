package agents

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// Postgres integration tests for the runtime instance registry. They run only when KEELGATE_TEST_DB_URL points at a
// database with the keelgate-agents migrations applied; otherwise they skip.
//
//	KEELGATE_TEST_DB_URL='postgres://keelgate:keelgate@localhost:5432/keelgate_test?sslmode=disable' \
//	  go test ./internal/agents/ -run Postgres_RuntimeRegistry
//
// signalRecorder collects the changes a registry publishes.
type signalRecorder struct {
	mu       sync.Mutex
	channels []string
	payloads []runtimeChange
}

func (s *signalRecorder) publish(_ context.Context, channel string, payload []byte) error {
	var c runtimeChange
	if err := json.Unmarshal(payload, &c); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.channels = append(s.channels, channel)
	s.payloads = append(s.payloads, c)
	return nil
}

func testRuntimeRegistry(t *testing.T) (*RuntimeRegistry, *signalRecorder, string) {
	t.Helper()
	dsn := os.Getenv("KEELGATE_TEST_DB_URL")
	if dsn == "" {
		t.Skip("set KEELGATE_TEST_DB_URL to run runtime registry Postgres integration tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		t.Skipf("database unreachable: %v", err)
	}
	tenant := "test-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM runtime_instances WHERE tenant_id=$1`, tenant)
		pool.Close()
	})
	rec := &signalRecorder{}
	return NewRuntimeRegistry(storage.NewPool(pool), rec.publish, nil), rec, tenant
}

func poolRecord(tenant, id, addr string) dockerruntime.Record {
	return dockerruntime.Record{ID: id, TenantID: tenant, Kind: dockerruntime.KindPool, Addr: netip.MustParseAddr(addr), State: dockerruntime.StateCreating}
}

func TestPostgres_RuntimeRegistryAddressesAreUniquePerTenantWhileLive(t *testing.T) {
	r, _, tenant := testRuntimeRegistry(t)
	ctx := context.Background()
	a, b := uuid.NewString(), uuid.NewString()
	if err := r.Insert(ctx, poolRecord(tenant, a, "172.30.9.10")); err != nil {
		t.Fatal(err)
	}
	if err := r.Insert(ctx, poolRecord(tenant, b, "172.30.9.10")); !errors.Is(err, dockerruntime.ErrAddrTaken) {
		t.Fatalf("second insert at a held address: err = %v, want ErrAddrTaken", err)
	}
	// A lost instance frees its address.
	if err := r.SetState(ctx, a, dockerruntime.StateLost); err != nil {
		t.Fatal(err)
	}
	if err := r.Insert(ctx, poolRecord(tenant, b, "172.30.9.10")); err != nil {
		t.Fatalf("insert at a freed address: %v", err)
	}
	if err := r.SetState(ctx, "missing", dockerruntime.StateReady); !errors.Is(err, dockerruntime.ErrNoRecord) {
		t.Errorf("SetState of an unknown id = %v, want ErrNoRecord", err)
	}
}

func TestPostgres_RuntimeRegistryKeepsTheEndOfADrain(t *testing.T) {
	r, _, tenant := testRuntimeRegistry(t)
	ctx := context.Background()
	id := uuid.NewString()
	if err := r.Insert(ctx, poolRecord(tenant, id, "172.30.9.30")); err != nil {
		t.Fatal(err)
	}
	if rec, err := r.Get(ctx, id); err != nil || !rec.DrainUntil.IsZero() {
		t.Fatalf("a new instance = %+v, %v, want no end of a drain", rec, err)
	}
	until := time.Now().Add(time.Hour).Truncate(time.Millisecond)
	if err := r.Drain(ctx, id, until); err != nil {
		t.Fatal(err)
	}
	recs, err := r.List(ctx, tenant)
	if err != nil || len(recs) != 1 || recs[0].State != dockerruntime.StateDraining || !recs[0].DrainUntil.Equal(until) {
		t.Errorf("rows = %+v, %v, want one draining until %s", recs, err, until)
	}
	if err = r.Drain(ctx, "missing", until); !errors.Is(err, dockerruntime.ErrNoRecord) {
		t.Errorf("Drain of an unknown id = %v, want ErrNoRecord", err)
	}
}

func TestPostgres_RuntimeRegistryBindTakesEachReadyPoolInstanceOnce(t *testing.T) {
	r, _, tenant := testRuntimeRegistry(t)
	ctx := context.Background()
	for i, addr := range []string{"172.30.9.11", "172.30.9.12"} {
		id := uuid.NewString()
		if err := r.Insert(ctx, poolRecord(tenant, id, addr)); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			// Only the second one is ready.
			continue
		}
		if err := r.SetState(ctx, id, dockerruntime.StateReady); err != nil {
			t.Fatal(err)
		}
	}
	bound, err := r.BindPool(ctx, tenant, "at-1", "cfg")
	if err != nil {
		t.Fatal(err)
	}
	if bound.Kind != dockerruntime.KindAgent || bound.State != dockerruntime.StateBound || bound.AgentTypeID != "at-1" || bound.Generation != 2 || bound.ConfigHash != "cfg" {
		t.Errorf("bound = %+v", bound)
	}
	if _, err = r.BindPool(ctx, tenant, "at-2", "cfg"); !errors.Is(err, dockerruntime.ErrNoPoolInstance) {
		t.Errorf("second bind with no ready instance left: err = %v, want ErrNoPoolInstance", err)
	}
	got, err := r.LookupInstance(ctx, tenant, bound.Addr)
	if err != nil || got.ID != bound.ID || got.AgentTypeID != "at-1" {
		t.Errorf("LookupInstance = %+v, %v", got, err)
	}
}

// A bind, a loss and a delete each publish one change on the Redis channel, after the row is written.
func TestPostgres_RuntimeRegistryPublishesBindLossAndRemove(t *testing.T) {
	r, sig, tenant := testRuntimeRegistry(t)
	ctx := context.Background()
	bound, lost := uuid.NewString(), uuid.NewString()
	for id, addr := range map[string]string{bound: "172.30.9.20", lost: "172.30.9.21"} {
		if err := r.Insert(ctx, poolRecord(tenant, id, addr)); err != nil {
			t.Fatal(err)
		}
		if err := r.SetState(ctx, id, dockerruntime.StateReady); err != nil {
			t.Fatal(err)
		}
	}
	if len(sig.payloads) != 0 {
		t.Fatalf("an insert and a ready state published %v, want nothing", sig.payloads)
	}
	rec, err := r.BindPool(ctx, tenant, "at-1", "cfg")
	if err != nil {
		t.Fatal(err)
	}
	other := lost
	if rec.ID == lost {
		other = bound
	}
	if err = r.SetState(ctx, other, dockerruntime.StateLost); err != nil {
		t.Fatal(err)
	}
	if err = r.Delete(ctx, rec.ID); err != nil {
		t.Fatal(err)
	}
	if err = r.Delete(ctx, rec.ID); err != nil {
		t.Errorf("deleting a missing row: %v", err)
	}
	var ops []string
	for i, p := range sig.payloads {
		if sig.channels[i] != "keelgate:runtime:instances" || p.TenantID != tenant || p.Addr == "" {
			t.Errorf("message %d = %s %+v", i, sig.channels[i], p)
		}
		ops = append(ops, p.Op)
	}
	if !slices.Equal(ops, []string{"bound", "lost", "removed"}) {
		t.Errorf("ops = %v, want bound, lost, removed and nothing for the repeated delete", ops)
	}
	if sig.payloads[0].ID != rec.ID || sig.payloads[0].Generation != 2 {
		t.Errorf("bind message = %+v", sig.payloads[0])
	}
}

// The time without use of a tool volume starts once, ends with a use, and a volume in use is never removed.
func TestPostgres_RuntimeRegistryUnusedToolVolumes(t *testing.T) {
	r, _, _ := testRuntimeRegistry(t)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = r.pool.Exec(context.Background(), `DELETE FROM unused_tool_volumes`) })
	start := time.Now().UTC().Truncate(time.Second)
	const day = 24 * time.Hour
	a, b := "kg-software-a-"+uuid.NewString(), "kg-software-b-"+uuid.NewString()
	sweep := func(at time.Time, volumes ...string) []string {
		t.Helper()
		out, err := r.UnusedToolVolumes(ctx, volumes, at, at.Add(-14*day))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := sweep(start, a, b); len(got) != 0 {
		t.Fatalf("unused from now on, and already expired: %v", got)
	}
	if err := r.UseToolVolume(ctx, b); err != nil {
		t.Fatal(err)
	}
	if got := sweep(start.Add(14*day), a, b); !slices.Equal(got, []string{a}) {
		t.Fatalf("expired = %v, want only %s", got, a)
	}
	removed := 0
	remove := func(context.Context) error { removed++; return nil }
	expired := func(volume string) error { return r.RemoveToolVolume(ctx, volume, start, remove) }
	if err := expired(b); err != nil || removed != 0 {
		t.Fatalf("a volume used since was removed (%d), %v", removed, err)
	}
	failed := errors.New("in use")
	if err := r.RemoveToolVolume(ctx, a, start, func(context.Context) error { return failed }); !errors.Is(err, failed) {
		t.Fatalf("error = %v", err)
	}
	// The failure kept its time.
	if got := sweep(start.Add(15*day), a, b); !slices.Equal(got, []string{a}) {
		t.Fatalf("expired after a failed removal = %v, want %s", got, a)
	}
	// Mounted again, and so not among the unused ones: the time starts anew.
	sweep(start.Add(16*day), b)
	if got := sweep(start.Add(17*day), a, b); len(got) != 0 {
		t.Fatalf("expired = %v right after a use", got)
	}
	if got := sweep(start.Add(18 * day)); len(got) != 0 {
		t.Fatalf("expired without any volume = %v", got)
	}
}

// A use in another process waits for a removal that has begun, and finds the volume gone instead of half there.
func TestPostgres_RuntimeRegistryUseWaitsForARemoval(t *testing.T) {
	r, _, _ := testRuntimeRegistry(t)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = r.pool.Exec(context.Background(), `DELETE FROM unused_tool_volumes`) })
	volume, now := "kg-software-c-"+uuid.NewString(), time.Now()
	if _, err := r.UnusedToolVolumes(ctx, []string{volume}, now, now); err != nil {
		t.Fatal(err)
	}
	used := make(chan error, 1)
	err := r.RemoveToolVolume(ctx, volume, now, func(context.Context) error {
		go func() { used <- r.UseToolVolume(ctx, volume) }()
		select {
		case <-used:
			t.Error("the use did not wait for the removal")
		case <-time.After(300 * time.Millisecond):
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = <-used; err != nil {
		t.Fatal(err)
	}
}
