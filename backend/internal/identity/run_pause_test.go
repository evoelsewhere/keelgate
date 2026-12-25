package identity

import (
	"context"
	"io"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

type memoryPause struct {
	pause  *RunPause
	atWork int
}

func (m *memoryPause) Current(context.Context) (*RunPause, error) { return m.pause, nil }

func (m *memoryPause) Pause(ctx context.Context, reason string, minutes int, record func(context.Context, RunPause) error) (RunPause, error) {
	now := time.Now().UTC()
	p := RunPause{Reason: reason, StartedAt: now, EndsAt: now.Add(time.Duration(minutes) * time.Minute)}
	m.pause = &p
	return p, record(ctx, p)
}

func (m *memoryPause) End(ctx context.Context, record func(context.Context, RunPause) error) error {
	if m.pause == nil {
		return nil
	}
	p := *m.pause
	m.pause = nil
	return record(ctx, p)
}

func (m *memoryPause) RunsAtWork(context.Context) (int, error) { return m.atWork, nil }

// The routes through their chains: everybody reads the pause, a reader of the settings also the runs at work, and only a
// person of the organization that manages the platform changes it.
func TestRunPauseRoutes(t *testing.T) {
	authService, _, _, _, _ := newFullTestService(t)
	logger := logging.NewLoggerWithOutput(io.Discard)
	settings, published := testPlatformSettings(fakePlatformTenants{ids: []string{"t1", "t2"}, managing: "t1", locked: true}, platformsettings.Values{})
	store := &memoryPause{atWork: 2}
	routes := []routescopes.RouteScope{
		{PathPrefix: "/api/v1/identity/run-pause", Method: "GET", RequiredScope: ""},
		{PathPrefix: "/api/v1/identity/platform-settings", Method: "*", RequiredScope: PlatformSettingsWriteScope},
	}
	call := func(allow bool, principal *Principal, method, path, body string) (int, string) {
		base := NewController(authService, &scopeGate{allow: allow}, routes, "/api/v1", logger)
		mux := api.NewMux(context.Background(), logger)
		mux.SetBasePath("/identity")
		NewPlatformSettingsController(base, settings, NewRunPauses(store, settings)).Boot(mux)
		req := httptest.NewRequestWithContext(t.Context(), method, "/identity"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if principal != nil {
			raw, err := authService.signToken(principal, "jti", "", "", time.Now(), time.Hour)
			if err != nil {
				t.Fatalf("sign token: %v", err)
			}
			req.Header.Set("Authorization", "Bearer "+raw)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	admin := &Principal{ID: "user-1", Type: PrincipalTypeHuman, TenantID: "t1"}
	other := &Principal{ID: "user-2", Type: PrincipalTypeHuman, TenantID: "t2"}
	agent := &Principal{ID: "agent-1", Type: PrincipalTypeAgent, TenantID: "t1"}
	const all, own = "/platform-settings/run-pause", "/run-pause"
	const deploy = `{"reason":" deployment of 1.4 "}`

	for _, tc := range []struct {
		name      string
		allow     bool
		principal *Principal
		method    string
		path      string
		body      string
		status    int
		contains  string
		without   string
	}{
		{"read without a token", true, nil, "GET", own, "", 401, "", ""},
		{"read with no pause", false, other, "GET", own, "", 200, `{"paused":false}`, ""},
		{"pause without the scope", false, admin, "PUT", all, deploy, 403, "", ""},
		{"pause from another organization", true, other, "PUT", all, deploy, 403, "not_platform_tenant", ""},
		{"pause by an agent with the scope", true, agent, "PUT", all, deploy, 403, "", ""},
		{"no reason", true, admin, "PUT", all, `{"reason":"  "}`, 400, "one line of 1 to 200", ""},
		{"two lines", true, admin, "PUT", all, `{"reason":"a\nb"}`, 400, "one line of 1 to 200", ""},
		{"a long reason", true, admin, "PUT", all, `{"reason":"` + strings.Repeat("é", 201) + `"}`, 400, "one line of 1 to 200", ""},
		{"no time", true, admin, "PUT", all, `{"reason":"a","minutes":0}`, 400, "from 1 to 1440", ""},
		{"more than a day", true, admin, "PUT", all, `{"reason":"a","minutes":1441}`, 400, "from 1 to 1440", ""},
		{"end with no pause", true, admin, "DELETE", all, "", 200, `"paused":false`, ""},
		{"pause", true, admin, "PUT", all, deploy, 200, `"reason":"deployment of 1.4"`, ""},
		{"read the runs at work", true, admin, "GET", all, "", 200, `"runs_at_work":2`, ""},
		{"read as everybody", false, other, "GET", own, "", 200, `"reason":"deployment of 1.4"`, "runs_at_work"},
		{"the runs at work from another organization", true, other, "GET", all, "", 403, "not_platform_tenant", "runs_at_work"},
		{"end from another organization", true, other, "DELETE", all, "", 403, "not_platform_tenant", ""},
		{"end by an agent with the scope", true, agent, "DELETE", all, "", 403, "", ""},
		{"end", true, admin, "DELETE", all, "", 200, `"paused":false`, "deployment"},
	} {
		status, body := call(tc.allow, tc.principal, tc.method, tc.path, tc.body)
		if status != tc.status || !strings.Contains(body, tc.contains) || tc.without != "" && strings.Contains(body, tc.without) {
			t.Errorf("%s: %d %s, want %d with %q and without %q", tc.name, status, body, tc.status, tc.contains, tc.without)
		}
	}
	var types []events.Type
	for _, e := range *published {
		types = append(types, e.Type)
		if p := e.Entity.(events.RunPausePayload); p.Reason != "deployment of 1.4" || e.Tenant != "t1" {
			t.Errorf("event = %+v", e)
		}
	}
	if !slices.Equal(types, []events.Type{events.RunsPaused, events.RunsResumed}) {
		t.Errorf("events = %v, want one pause and one end", types)
	}
}

// Two hours unless the person says otherwise.
func TestRunPauseDefaultTime(t *testing.T) {
	if defaultPauseMinutes != 120 || maxPauseMinutes != 1440 {
		t.Errorf("default %d and most %d minutes", defaultPauseMinutes, maxPauseMinutes)
	}
}
