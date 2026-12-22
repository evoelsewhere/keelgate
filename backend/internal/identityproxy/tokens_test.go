package identityproxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func discardLogger() logging.Logger { return logging.NewLoggerWithOutput(io.Discard) }

// scriptedExchanger answers ExchangeInstance from a script and counts the calls.
type scriptedExchanger struct {
	mu      sync.Mutex
	calls   int
	refs    []identityclient.InstanceRef
	bearers []string
	// ttl is the lifetime of the next token. err, when set, fails the call.
	ttl time.Duration
	err error
	now func() time.Time
}

func (s *scriptedExchanger) ExchangeInstance(_ context.Context, bearer string, ref identityclient.InstanceRef) (string, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.refs = append(s.refs, ref)
	s.bearers = append(s.bearers, bearer)
	if s.err != nil {
		return "", time.Time{}, s.err
	}
	return fmt.Sprintf("jwt-%d", s.calls), s.now().Add(s.ttl), nil
}

func (s *scriptedExchanger) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *scriptedExchanger) script(ttl time.Duration, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ttl, s.err = ttl, err
}

func systemBearer(context.Context) (string, error) { return "sys-token", nil }

func testInstance(generation int64) agentsclient.Instance {
	return agentsclient.Instance{
		ID: "c1", TenantID: "acme", Kind: agentsclient.InstanceKindAgent, AgentTypeID: "at-1",
		Addr: "10.7.0.4", State: agentsclient.InstanceStateBound, Generation: generation,
	}
}

// newTestTokens wires a cache with a controllable clock.
func newTestTokens(ex *scriptedExchanger) (*InstanceTokens, *time.Time) {
	now := time.Now()
	clock := &now
	ex.now = func() time.Time { return *clock }
	ex.ttl = 15 * time.Minute
	tokens := NewInstanceTokens(ex, systemBearer, discardLogger(), Config{})
	tokens.now = func() time.Time { return *clock }
	return tokens, clock
}

func TestInstanceTokens_ExchangesOnceAndCaches(t *testing.T) {
	ex := &scriptedExchanger{}
	tokens, _ := newTestTokens(ex)

	for range 3 {
		tok, err := tokens.Token(context.Background(), testInstance(1))
		if err != nil || tok != "jwt-1" {
			t.Fatalf("Token = %q, %v", tok, err)
		}
	}
	if ex.callCount() != 1 {
		t.Errorf("exchanged %d times, want 1", ex.callCount())
	}
	if ex.refs[0] != (identityclient.InstanceRef{ID: "c1", TenantID: "acme", Addr: "10.7.0.4"}) || ex.bearers[0] != "sys-token" {
		t.Errorf("exchange call = %+v bearer %q", ex.refs[0], ex.bearers[0])
	}
}

func TestInstanceTokens_RefreshesAheadOfExpiry(t *testing.T) {
	ex := &scriptedExchanger{}
	tokens, clock := newTestTokens(ex)

	if tok, _ := tokens.Token(context.Background(), testInstance(1)); tok != "jwt-1" {
		t.Fatalf("first token %q", tok)
	}
	*clock = clock.Add(15*time.Minute - 2*defaultRefreshThreshold) // still outside the threshold
	if tok, _ := tokens.Token(context.Background(), testInstance(1)); tok != "jwt-1" || ex.callCount() != 1 {
		t.Fatalf("token %q after %d calls, want the cached one", tok, ex.callCount())
	}
	*clock = clock.Add(defaultRefreshThreshold + time.Second) // inside the threshold
	if tok, _ := tokens.Token(context.Background(), testInstance(1)); tok != "jwt-2" {
		t.Fatalf("token %q, want a refreshed one", tok)
	}
}

func TestInstanceTokens_FailedRefreshKeepsAValidToken(t *testing.T) {
	ex := &scriptedExchanger{}
	tokens, clock := newTestTokens(ex)
	if _, err := tokens.Token(context.Background(), testInstance(1)); err != nil {
		t.Fatal(err)
	}

	ex.script(15*time.Minute, errors.New("identity down"))
	*clock = clock.Add(15*time.Minute - defaultRefreshThreshold/2) // inside the threshold, not expired
	tok, err := tokens.Token(context.Background(), testInstance(1))
	if err != nil || tok != "jwt-1" {
		t.Fatalf("Token = %q, %v; want the still-valid token", tok, err)
	}

	*clock = clock.Add(defaultRefreshThreshold) // now expired
	*clock = clock.Add(defaultBackoffMax)       // past the retry gate
	if tok, err = tokens.Token(context.Background(), testInstance(1)); err == nil {
		t.Fatalf("Token = %q, nil; want a failure once the token expired", tok)
	}
}

// A bind bumps the generation, and a token minted for the previous binding must never be served.
func TestInstanceTokens_GenerationChangeForcesANewExchange(t *testing.T) {
	ex := &scriptedExchanger{}
	tokens, _ := newTestTokens(ex)
	if tok, _ := tokens.Token(context.Background(), testInstance(1)); tok != "jwt-1" {
		t.Fatalf("token %q", tok)
	}
	if tok, _ := tokens.Token(context.Background(), testInstance(2)); tok != "jwt-2" {
		t.Fatalf("token %q after the generation changed, want a new exchange", tok)
	}

	// The new binding cannot be exchanged: the old token is not an acceptable fallback.
	ex.script(15*time.Minute, errors.New("identity down"))
	if tok, err := tokens.Token(context.Background(), testInstance(3)); err == nil {
		t.Fatalf("Token = %q, nil; a token of generation 2 must not serve generation 3", tok)
	}
}

func TestInstanceTokens_FailureBacksOffAndRecovers(t *testing.T) {
	ex := &scriptedExchanger{}
	tokens, clock := newTestTokens(ex)
	ex.script(15*time.Minute, errors.New("identity down"))

	if _, err := tokens.Token(context.Background(), testInstance(1)); err == nil {
		t.Fatal("expected a failure")
	}
	// Inside the retry gate identity is not called again.
	if _, err := tokens.Token(context.Background(), testInstance(1)); err == nil || ex.callCount() != 1 {
		t.Fatalf("err = %v after %d calls, want the remembered failure without a call", err, ex.callCount())
	}
	// Past the gate it tries again, and a success clears the failure.
	ex.script(15*time.Minute, nil)
	*clock = clock.Add(defaultBackoffInitial + time.Millisecond)
	tok, err := tokens.Token(context.Background(), testInstance(1))
	if err != nil || tok == "" {
		t.Fatalf("Token = %q, %v after recovery", tok, err)
	}
}

func TestInstanceTokens_RefusalIsDistinctAndRemembered(t *testing.T) {
	ex := &scriptedExchanger{}
	tokens, clock := newTestTokens(ex)
	ex.script(15*time.Minute, fmt.Errorf("%w: pool instance", identityclient.ErrExchangeRefused))

	_, err := tokens.Token(context.Background(), testInstance(1))
	if !errors.Is(err, ErrInstanceRefused) {
		t.Fatalf("err = %v, want ErrInstanceRefused", err)
	}
	if _, err = tokens.Token(context.Background(), testInstance(1)); !errors.Is(err, ErrInstanceRefused) || ex.callCount() != 1 {
		t.Fatalf("err = %v after %d calls, want the remembered refusal", err, ex.callCount())
	}
	*clock = clock.Add(defaultRefusedTTL + time.Millisecond)
	ex.script(15*time.Minute, nil)
	if tok, err := tokens.Token(context.Background(), testInstance(1)); err != nil || tok == "" {
		t.Fatalf("Token = %q, %v after the refusal expired", tok, err)
	}
}

func TestInstanceTokens_NoComponentTokenFailsClosed(t *testing.T) {
	ex := &scriptedExchanger{}
	tokens, _ := newTestTokens(ex)
	tokens.bearer = func(context.Context) (string, error) { return "", errors.New("identity unreachable") }
	if _, err := tokens.Token(context.Background(), testInstance(1)); err == nil {
		t.Fatal("expected a failure without the component token")
	}
	if ex.callCount() != 0 {
		t.Errorf("exchange called %d times without a bearer", ex.callCount())
	}
}

func TestInstanceTokens_InstancesDoNotShareTokens(t *testing.T) {
	ex := &scriptedExchanger{}
	tokens, _ := newTestTokens(ex)
	other := testInstance(1)
	other.ID, other.Addr = "c2", "10.7.0.5"

	a, _ := tokens.Token(context.Background(), testInstance(1))
	b, _ := tokens.Token(context.Background(), other)
	if a == b {
		t.Fatalf("two instances got the same token %q", a)
	}
}

func TestInstanceTokens_InvalidateAndIdleEviction(t *testing.T) {
	ex := &scriptedExchanger{}
	tokens, clock := newTestTokens(ex)
	if _, err := tokens.Token(context.Background(), testInstance(1)); err != nil {
		t.Fatal(err)
	}

	tokens.Invalidate("acme", "c1")
	if tokens.Len() != 0 {
		t.Fatalf("Len = %d after Invalidate", tokens.Len())
	}
	if tok, _ := tokens.Token(context.Background(), testInstance(1)); tok != "jwt-2" {
		t.Fatalf("token %q after Invalidate, want a new exchange", tok)
	}

	*clock = clock.Add(defaultIdleTTL + time.Second)
	tokens.evictIdle()
	if tokens.Len() != 0 {
		t.Errorf("Len = %d after the idle window", tokens.Len())
	}
}

func TestInstanceTokens_ConcurrentRequestsShareOneExchange(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	ex := exchangerFunc(func(context.Context, string, identityclient.InstanceRef) (string, time.Time, error) {
		calls.Add(1)
		<-release
		return "jwt", time.Now().Add(time.Hour), nil
	})
	tokens := NewInstanceTokens(ex, systemBearer, discardLogger(), Config{})

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if tok, err := tokens.Token(context.Background(), testInstance(1)); err != nil || tok != "jwt" {
				t.Errorf("Token = %q, %v", tok, err)
			}
		})
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Errorf("exchanged %d times, want 1", calls.Load())
	}
}

type exchangerFunc func(context.Context, string, identityclient.InstanceRef) (string, time.Time, error)

func (f exchangerFunc) ExchangeInstance(ctx context.Context, bearer string, ref identityclient.InstanceRef) (string, time.Time, error) {
	return f(ctx, bearer, ref)
}

// gate is a call to identity that lasts until release is closed, and fails when
// its context ends first, as an HTTP call does.
type gate struct {
	entered, release chan struct{}
	calls            atomic.Int32
}

func newGate() *gate { return &gate{entered: make(chan struct{}, 8), release: make(chan struct{})} }

func (g *gate) pass(ctx context.Context) error {
	g.calls.Add(1)
	g.entered <- struct{}{}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-g.release:
		return nil
	}
}

// leaveDuring runs call with a context that is canceled while g holds it.
func leaveDuring(g *gate, call func(context.Context)) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		call(ctx)
	}()
	<-g.entered
	cancel()
	// Give the canceled call time to return, if it follows the client.
	time.Sleep(50 * time.Millisecond)
	close(g.release)
	<-done
}

type gatedExchanger struct{ *gate }

func (e gatedExchanger) ExchangeInstance(ctx context.Context, _ string, _ identityclient.InstanceRef) (string, time.Time, error) {
	if err := e.pass(ctx); err != nil {
		return "", time.Time{}, err
	}
	return "jwt-1", time.Now().Add(time.Hour), nil
}

func TestInstanceTokens_AnExchangeOutlivesTheClientThatStartedIt(t *testing.T) {
	g := newGate()
	tokens := NewInstanceTokens(gatedExchanger{g}, systemBearer, discardLogger(), Config{})

	leaveDuring(g, func(ctx context.Context) { _, _ = tokens.Token(ctx, testInstance(1)) })

	tok, err := tokens.Token(context.Background(), testInstance(1))
	if err != nil || tok != "jwt-1" || g.calls.Load() != 1 {
		t.Errorf("next request = %q, %v after %d exchanges; want the token of the first", tok, err, g.calls.Load())
	}
}
