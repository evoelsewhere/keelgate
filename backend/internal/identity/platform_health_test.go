package identity

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/servicehealth"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

// fakeParts answers for every part of the platform. A url answers with the error it names.
type fakeParts struct {
	services map[string]error
	pingErr  error
	cacheErr error
	relay    EventRelayHealth
	relayErr error
	checks   atomic.Int32
}

func (f *fakeParts) Check(_ context.Context, url string) error {
	f.checks.Add(1)
	return f.services[url]
}
func (f *fakeParts) Ping(context.Context) error   { return f.pingErr }
func (f *fakeParts) Health(context.Context) error { return f.cacheErr }
func (f *fakeParts) EventRelay(context.Context) (EventRelayHealth, error) {
	return f.relay, f.relayErr
}

func testPlatformHealth(t *testing.T, f *fakeParts) *PlatformHealth {
	t.Helper()
	settings, _ := testPlatformSettings(fakePlatformTenants{ids: []string{"t1", "t2"}, managing: "t1"}, platformsettings.Values{})
	targets := []HealthTarget{{ID: "policy", URL: "http://policy.internal:1"}, {ID: "agents", URL: "http://agents.internal:2"}}
	return NewPlatformHealth(targets, f, f, f, settings, logging.NewLoggerWithOutput(io.Discard))
}

func TestPlatformHealth_SaysHowEachPartAnswered(t *testing.T) {
	refused := errors.New("dial tcp 10.0.0.7:2: connection refused")
	f := &fakeParts{
		services: map[string]error{"http://policy.internal:1": servicehealth.ErrNotReady, "http://agents.internal:2": refused},
		cacheErr: refused, relay: EventRelayHealth{Waiting: 3, OldestWaitingSeconds: 40, CountedUpTo: healthCountUpTo},
	}
	got, err := testPlatformHealth(t, f).View(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[string]HealthStatus{}
	for _, p := range append(got.Services, got.Dependencies...) {
		statuses[p.ID] = p.Status
		if (p.Status == HealthNoAnswer) != (p.LatencyMS == nil) && p.ID != ServiceName {
			t.Errorf("%s: %+v, want a latency only with an answer", p.ID, p)
		}
	}
	want := map[string]HealthStatus{
		ServiceName: HealthUp, "policy": HealthNotReady, "agents": HealthNoAnswer, healthDatabase: HealthUp, healthCache: HealthNoAnswer,
	}
	for id, status := range want {
		if statuses[id] != status {
			t.Errorf("%s = %q, want %q", id, statuses[id], status)
		}
	}
	if got.EventRelay == nil || *got.EventRelay != f.relay {
		t.Errorf("relay = %+v, want %+v", got.EventRelay, f.relay)
	}
}

// A count that was not read is left out. A zero would say that nothing waits.
func TestPlatformHealth_LeavesOutARelayThatWasNotRead(t *testing.T) {
	got, err := testPlatformHealth(t, &fakeParts{relayErr: errors.New("timeout")}).View(context.Background(), "t1")
	if err != nil || got.EventRelay != nil {
		t.Errorf("relay = %+v, %v; want none", got.EventRelay, err)
	}
}

func TestPlatformHealth_SlowAnswer(t *testing.T) {
	h := testPlatformHealth(t, &fakeParts{})
	part := h.part(context.Background(), "x", func(context.Context) error { time.Sleep(healthSlowAfter + 10*time.Millisecond); return nil })
	if part.Status != HealthSlow || part.LatencyMS == nil || *part.LatencyMS < healthSlowAfter.Milliseconds() {
		t.Errorf("part = %+v, want a slow one", part)
	}
}

func TestPlatformHealth_ChecksOnceForManyReaders(t *testing.T) {
	f := &fakeParts{}
	h := testPlatformHealth(t, f)
	for range 5 {
		if _, err := h.View(context.Background(), "t1"); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.checks.Load(); n != 2 {
		t.Errorf("%d checks of 2 services for 5 readers, want 2", n)
	}
	h.last.CheckedAt = time.Now().Add(-healthKeptFor)
	if _, err := h.View(context.Background(), "t1"); err != nil || f.checks.Load() != 4 {
		t.Errorf("%d checks after the answer grew old, %v; want 4", f.checks.Load(), err)
	}
}

// Only a reader of the settings in the tenant that manages the platform is answered, and the answer names no address.
func TestPlatformHealthRoute(t *testing.T) {
	authService, _, _, _, _ := newFullTestService(t)
	logger := logging.NewLoggerWithOutput(io.Discard)
	settings, _ := testPlatformSettings(fakePlatformTenants{ids: []string{"t1", "t2"}, managing: "t1"}, platformsettings.Values{})
	routes := []routescopes.RouteScope{{PathPrefix: "/api/v1/identity/platform-settings", Method: "GET", RequiredScope: PlatformSettingsReadScope}}
	f := &fakeParts{services: map[string]error{"http://agents.internal:2": errors.New("dial tcp 10.0.0.7:2: connection refused")}}
	call := func(allow bool, tenant string, h *PlatformHealth) (int, string) {
		mux := api.NewMux(context.Background(), logger)
		mux.SetBasePath("/identity")
		NewPlatformSettingsController(NewController(authService, &scopeGate{allow: allow}, routes, "/api/v1", logger), settings, nil).WithHealth(h).Boot(mux)
		raw, err := authService.signToken(&Principal{ID: "user-1", Type: PrincipalTypeHuman, TenantID: tenant}, "jti", "", "", time.Now(), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/identity/platform-settings/service-health", nil)
		req.Header.Set("Authorization", "Bearer "+raw)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	for _, tc := range []struct {
		name   string
		allow  bool
		tenant string
		health *PlatformHealth
		want   int
	}{
		{"without the scope", false, "t1", testPlatformHealth(t, f), http.StatusForbidden},
		{"another tenant", true, "t2", testPlatformHealth(t, f), http.StatusForbidden},
		{"not wired", true, "t1", nil, http.StatusServiceUnavailable},
		{"an operator", true, "t1", testPlatformHealth(t, f), http.StatusOK},
	} {
		code, body := call(tc.allow, tc.tenant, tc.health)
		if code != tc.want {
			t.Errorf("%s: %d %s, want %d", tc.name, code, body, tc.want)
		}
		for _, secret := range []string{"internal", "10.0.0.7", "refused"} {
			if strings.Contains(body, secret) {
				t.Errorf("%s: the answer holds %q: %s", tc.name, secret, body)
			}
		}
	}
}
