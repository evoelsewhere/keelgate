package inferencegw

import (
	"context"
	"errors"
	"io"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// countingCatalog holds one model named after the writes committed so far. Its
// first snapshot is read at once and returned only when held is closed.
type countingCatalog struct {
	CatalogRepository
	mu      sync.Mutex
	writes  int
	reads   int
	held    chan struct{}
	reading chan struct{}
	err     error
}

func (c *countingCatalog) ChangeProviderModel(context.Context, ProviderName, string, ProviderModelChange) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.writes++
	return nil
}

func (c *countingCatalog) LoadSnapshot(ctx context.Context) (*virtualCatalogSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.reads++
	first, writes, err := c.reads == 1, c.writes, c.err
	c.mu.Unlock()
	if first && c.held != nil {
		close(c.reading)
		<-c.held
	}
	if err != nil {
		return nil, err
	}
	return newTestSnap([]VirtualModel{{Family: "a", Name: "after-" + strconv.Itoa(writes), Enabled: true}}, nil), nil
}

func newTestCatalogStore(repo CatalogRepository) (*CatalogStore, *RoutingEngine) {
	router := NewRoutingEngine(nil, nil, nil)
	return NewCatalogStore(repo, router, logging.NewLoggerWithOutput(io.Discard)), router
}

func write(ctx context.Context, store *CatalogStore) error {
	return store.ChangeProviderModel(ctx, "bedrock", "m", ProviderModelChange{})
}

func TestCatalogStore_OverlappingWritesEndOnTheNewestCatalog(t *testing.T) {
	repo := &countingCatalog{held: make(chan struct{}), reading: make(chan struct{})}
	store, router := newTestCatalogStore(repo)
	var done sync.WaitGroup
	done.Go(func() { _ = write(context.Background(), store) })
	<-repo.reading // the first write read its snapshot and has not stored it yet
	second := make(chan struct{})
	done.Go(func() {
		defer close(second)
		_ = write(context.Background(), store)
	})
	select {
	case <-second:
	case <-time.After(100 * time.Millisecond):
		// The second reload waits for the first.
	}

	close(repo.held)
	done.Wait()

	if got := router.VirtualModels()[0].Name; got != "after-2" {
		t.Errorf("the gateway routes by %s, want the catalog with both writes", got)
	}
}

func TestCatalogStore_AClientThatLeftStillGetsItsWriteRouted(t *testing.T) {
	store, router := newTestCatalogStore(&countingCatalog{})
	ctx, leave := context.WithCancel(context.Background())
	leave() // the browser closes as the write commits

	if err := write(ctx, store); err != nil {
		t.Fatalf("write = %v, want success", err)
	}

	if vms := router.VirtualModels(); len(vms) != 1 || vms[0].Name != "after-1" {
		t.Errorf("catalog = %+v, want the one with the write", vms)
	}
}

// The write is stored, so a failed reload is not the caller's error. The router
// keeps its catalog until a later reload.
func TestCatalogStore_AFailedReloadKeepsTheCatalog(t *testing.T) {
	repo := &countingCatalog{}
	store, router := newTestCatalogStore(repo)
	if err := write(context.Background(), store); err != nil {
		t.Fatalf("write: %v", err)
	}
	repo.err = errors.New("connection refused")

	if err := write(context.Background(), store); err != nil {
		t.Errorf("write = %v, want success", err)
	}

	if vms := router.VirtualModels(); len(vms) != 1 || vms[0].Name != "after-1" {
		t.Errorf("catalog = %+v, want the one loaded before", vms)
	}
}
