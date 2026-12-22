package policy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/bundle"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// pastRefusalAge is longer than the age at which a bundle no longer backs a refusal.
const pastRefusalAge = 1100 * time.Millisecond

// toyAuthz allows a request whose required scope is listed in data.granted.
const toyAuthz = `package keelgate.authz

default allow := false

allow if input.required_scope in data.granted

default reason := "deny:no_matching_grant"

reason := "allow" if allow

principal_all_scopes := data.granted
`

// scopesBundle is a bundle granting every principal the given scopes.
func scopesBundle(t *testing.T, scopes ...string) []byte {
	t.Helper()
	module, err := ast.ParseModule("authz.rego", toyAuthz)
	if err != nil {
		t.Fatalf("parse module: %v", err)
	}
	granted := make([]any, len(scopes))
	for i, s := range scopes {
		granted[i] = s
	}
	b := bundle.Bundle{
		Data:    map[string]any{"granted": granted},
		Modules: []bundle.ModuleFile{{URL: "/authz.rego", Path: "/authz.rego", Raw: []byte(toyAuthz), Parsed: module}},
	}
	var buf bytes.Buffer
	if err := bundle.NewWriter(&buf).Write(b); err != nil {
		t.Fatalf("write bundle: %v", err)
	}
	return buf.Bytes()
}

// policyServer serves one tenant's bundle as the policy service does, with an
// ETag and 304, and counts what it is asked.
type policyServer struct {
	mu        sync.Mutex
	data      []byte
	revision  int
	hang      chan struct{} // non-nil: requests wait on it
	requests  atomic.Int32
	downloads atomic.Int32
}

func (p *policyServer) set(data []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.data = data
	p.revision++
}

func (p *policyServer) stall() (release func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	hang := make(chan struct{})
	p.hang = hang
	return func() { close(hang) }
}

func (p *policyServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.requests.Add(1)
	p.mu.Lock()
	data, etag, hang := p.data, fmt.Sprintf("%q", fmt.Sprint(p.revision)), p.hang
	p.mu.Unlock()
	if hang != nil {
		<-hang
	}
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	p.downloads.Add(1)
	_, _ = w.Write(data)
}

// lockedBuffer is a log sink that concurrent writers may share.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func refusalEngine(t *testing.T, p *policyServer, logs io.Writer) *engine {
	t.Helper()
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	return newEngine(srv.URL, time.Hour, logging.NewLoggerWithOutput(logs))
}

// use asks whether the caller may use the named model.
func use(name string) CheckInput {
	return CheckInput{Claims: queryTestClaims(), ResourceType: "inference", PathSegments: []string{name}, Action: "use"}
}

func mustCheck(t *testing.T, e *engine, name string) Result {
	t.Helper()
	res, err := e.Check(context.Background(), use(name))
	if err != nil {
		t.Fatalf("Check(%s): %v", name, err)
	}
	return res
}

func TestPollSendsTheRevisionAndKeepsAnUnchangedBundle(t *testing.T) {
	t.Parallel()
	p := &policyServer{}
	p.set(scopesBundle(t, "inference:a:use"))
	e := refusalEngine(t, p, io.Discard)
	mustCheck(t, e, "a")
	loaded := e.bundles["t1"]

	for range 3 {
		e.refreshAll(context.Background())
	}

	if got := p.requests.Load(); got != 4 {
		t.Fatalf("requests = %d, want the first load and 3 polls", got)
	}
	if got := p.downloads.Load(); got != 1 {
		t.Errorf("downloads = %d, want only the first load", got)
	}
	if e.bundles["t1"] != loaded {
		t.Error("an unchanged bundle was compiled again")
	}
	if !mustCheck(t, e, "a").Allow {
		t.Error("the kept bundle no longer allows")
	}
}

// Each case writes a grant after the engine loaded its copy.
func TestAGrantWrittenAfterTheCopyWasLoaded(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		ask  func(t *testing.T, e *engine) bool
	}{
		{name: "Check allows it", ask: func(t *testing.T, e *engine) bool {
			return mustCheck(t, e, "b").Allow
		}},
		{name: "Query lists it", ask: func(t *testing.T, e *engine) bool {
			got, err := e.Query(context.Background(), QueryInput{
				Claims: queryTestClaims(), ResourceType: "inference", Action: "use",
				Candidates: []Candidate{{ID: "a", PathSegments: []string{"a"}}, {ID: "b", PathSegments: []string{"b"}}},
			})
			if err != nil {
				t.Fatalf("Query: %v", err)
			}
			return slices.Equal(got, []string{"a", "b"})
		}},
		{name: "Scopes reads it when asked for current scopes", ask: func(t *testing.T, e *engine) bool {
			got, err := e.Scopes(context.Background(), ScopesInput{Claims: queryTestClaims(), Current: true})
			if err != nil {
				t.Fatalf("Scopes: %v", err)
			}
			return slices.Contains(got, "inference:b:use")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := &policyServer{}
			p.set(scopesBundle(t, "inference:a:use"))
			e := refusalEngine(t, p, io.Discard)
			mustCheck(t, e, "a")
			p.set(scopesBundle(t, "inference:a:use", "inference:b:use"))
			time.Sleep(pastRefusalAge)

			if !tt.ask(t, e) {
				t.Error("the grant written after the copy was loaded is not seen")
			}
		})
	}
}

func TestAllowedRequestsAndPlainScopesDoNotAskThePolicyService(t *testing.T) {
	t.Parallel()
	p := &policyServer{}
	p.set(scopesBundle(t, "inference:a:use"))
	e := refusalEngine(t, p, io.Discard)
	mustCheck(t, e, "a")
	time.Sleep(pastRefusalAge)

	mustCheck(t, e, "a")
	if _, err := e.Query(context.Background(), QueryInput{
		Claims: queryTestClaims(), ResourceType: "inference", Action: "use",
		Candidates: []Candidate{{ID: "a", PathSegments: []string{"a"}}},
	}); err != nil {
		t.Fatalf("Query: %v", err)
	}
	if _, err := e.Scopes(context.Background(), ScopesInput{Claims: queryTestClaims()}); err != nil {
		t.Fatalf("Scopes: %v", err)
	}

	if got := p.requests.Load(); got != 1 {
		t.Errorf("requests = %d, want only the first load", got)
	}
}

// 100 refusals at once share one request, and later ones in the same second send none.
func TestRefusalsAskThePolicyServiceOncePerSecond(t *testing.T) {
	t.Parallel()
	p := &policyServer{}
	p.set(scopesBundle(t, "inference:a:use"))
	e := refusalEngine(t, p, io.Discard)
	mustCheck(t, e, "a")
	time.Sleep(pastRefusalAge)

	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			if res, err := e.Check(context.Background(), use("b")); err != nil || res.Allow {
				t.Errorf("Check = %+v, %v, want a refusal", res, err)
			}
		})
	}
	wg.Wait()
	mustCheck(t, e, "b")

	if got := p.requests.Load(); got != 2 {
		t.Errorf("requests = %d, want the first load and one for the refusals", got)
	}
	if got := p.downloads.Load(); got != 1 {
		t.Errorf("downloads = %d, want only the first load", got)
	}
}

func TestRefusalStandsWhenThePolicyServiceDoesNotAnswer(t *testing.T) {
	t.Parallel()
	p := &policyServer{}
	p.set(scopesBundle(t, "inference:a:use"))
	logs := &lockedBuffer{}
	e := refusalEngine(t, p, logs)
	mustCheck(t, e, "a")
	time.Sleep(pastRefusalAge)
	release := p.stall()
	t.Cleanup(release) // runs before the server closes

	start := time.Now()
	res := mustCheck(t, e, "b")
	took := time.Since(start)
	mustCheck(t, e, "b")

	if res.Allow || res.Reason != "deny:no_matching_grant" {
		t.Errorf("result = %+v, want the earlier refusal", res)
	}
	if took < 1500*time.Millisecond || took > 5*time.Second {
		t.Errorf("refused after %s, want about 2s", took)
	}
	if got := p.requests.Load(); got != 2 {
		t.Errorf("requests = %d, want the failed try to count", got)
	}
	if !strings.Contains(logs.String(), "bundle refresh before a refusal failed") {
		t.Errorf("the failure is not logged: %s", logs.String())
	}
}

// The shared request does not end with the request that started it.
func TestRefusalRefreshOutlivesTheRequestThatStartedIt(t *testing.T) {
	t.Parallel()
	p := &policyServer{}
	p.set(scopesBundle(t, "inference:a:use"))
	e := refusalEngine(t, p, io.Discard)
	mustCheck(t, e, "a")
	p.set(scopesBundle(t, "inference:a:use", "inference:b:use"))
	time.Sleep(pastRefusalAge)
	release := p.stall()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	first := make(chan Result, 1)
	go func() {
		res, _ := e.Check(ctx, use("b"))
		first <- res
	}()
	select {
	case res := <-first:
		if res.Allow {
			t.Error("the cancelled request was allowed")
		}
	case <-time.After(time.Second):
		t.Fatal("the cancelled request still waits for the policy service")
	}

	second := make(chan Result, 1)
	go func() {
		res, _ := e.Check(context.Background(), use("b"))
		second <- res
	}()
	time.Sleep(100 * time.Millisecond)
	release()

	if res := <-second; !res.Allow {
		t.Errorf("second request = %+v, want the grant from the shared request", res)
	}
	if got := p.requests.Load(); got != 2 {
		t.Errorf("requests = %d, want the waiting request to share the first one", got)
	}
}
