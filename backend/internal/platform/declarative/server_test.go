package declarative

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

type fakeApplier struct {
	applied Item
	deleted [2]string
	listed  string
	result  Result
	items   []Declared
	err     error
}

func (f *fakeApplier) Apply(_ context.Context, item Item) (Result, error) {
	f.applied = item
	return f.result, f.err
}

func (f *fakeApplier) Delete(_ context.Context, tenantID, name string) error {
	f.deleted = [2]string{tenantID, name}
	return f.err
}

func (f *fakeApplier) List(_ context.Context, tenantID string) ([]Declared, error) {
	f.listed = tenantID
	return f.items, f.err
}

// claimsFromHeader stands in for token verification: X-Test-Principal holds
// "TYPE/name".
var claimsFromHeader = mw.NewMiddleware(func(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := r.Header.Get("X-Test-Principal"); p != "" {
			typ, name, _ := strings.Cut(p, "/")
			claims := &token.PlatformClaims{Keelgate: token.KeelgateClaims{PrincipalType: token.PrincipalType(typ), DisplayName: name}}
			r = r.WithContext(token.WithClaims(r.Context(), claims))
		}
		next.ServeHTTP(w, r)
	})
})

func newTestServer(t *testing.T, appliers map[string]Applier) *httptest.Server {
	t.Helper()
	logger := logging.NewLoggerWithOutput(io.Discard)
	c := NewController(nil, logger, appliers)
	c.auth = claimsFromHeader
	srv := httptest.NewServer(api.NewAPI(context.Background(), logger).Server(context.Background(), 0, "/", nil, c).Handler)
	t.Cleanup(srv.Close)
	return srv
}

func call(t *testing.T, srv *httptest.Server, method, path, principal, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if principal != "" {
		req.Header.Set("X-Test-Principal", principal)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

const configCommand = "SYSTEM/config"

func TestControllerApply(t *testing.T) {
	agents := &fakeApplier{result: Result{Outcome: OutcomeProjected, ID: "a1", Ready: true}}
	srv := newTestServer(t, map[string]Applier{KindAgents: agents, KindEnvironments: &fakeApplier{}})

	status, body := call(t, srv, http.MethodPost, "/internal/declared/agents", configCommand,
		`{"tenant_id":"acme","namespace":"keelgate-tenant-acme","name":"reviewer","uid":"u1","generation":2,"spec":{"displayName":"R"},"repository":"github.com/acme/agents","refs":{"go-build":"e1"},"secret":"c2VjcmV0"}`)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, body)
	}
	var res Result
	if err := json.Unmarshal([]byte(body), &res); err != nil || res != agents.result {
		t.Errorf("result = %+v (%v), want %+v", res, err, agents.result)
	}
	got := agents.applied
	if got.TenantID != "acme" || got.Name != "reviewer" || got.UID != "u1" || got.Generation != 2 || got.Repository != "github.com/acme/agents" ||
		string(got.Spec) != `{"displayName":"R"}` || got.Refs["go-build"] != "e1" || string(got.Secret) != "secret" {
		t.Errorf("applied item = %+v", got)
	}
}

func TestControllerApplyErrors(t *testing.T) {
	failing := &fakeApplier{err: errors.New("db down")}
	srv := newTestServer(t, map[string]Applier{KindAgents: failing})
	cases := []struct {
		name, path, body string
		want             int
	}{
		{"unknown kind", "/internal/declared/widgets", `{"tenant_id":"a","namespace":"ns","name":"n","uid":"u","spec":{}}`, http.StatusNotFound},
		{"missing namespace", "/internal/declared/agents", `{"tenant_id":"a","name":"n","uid":"u","spec":{}}`, http.StatusBadRequest},
		{"missing uid", "/internal/declared/agents", `{"tenant_id":"a","name":"n","spec":{}}`, http.StatusBadRequest},
		{"null spec", "/internal/declared/agents", `{"tenant_id":"a","namespace":"ns","name":"n","uid":"u","spec":null}`, http.StatusBadRequest},
		{"missing spec", "/internal/declared/agents", `{"tenant_id":"a","name":"n","uid":"u"}`, http.StatusBadRequest},
		{"bad json", "/internal/declared/agents", `{`, http.StatusBadRequest},
		{"applier error", "/internal/declared/agents", `{"tenant_id":"a","namespace":"ns","name":"n","uid":"u","spec":{}}`, http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if status, body := call(t, srv, http.MethodPost, tc.path, configCommand, tc.body); status != tc.want {
				t.Errorf("status %d, want %d: %s", status, tc.want, body)
			}
		})
	}
}

func TestControllerDeleteAndList(t *testing.T) {
	triggers := &fakeApplier{items: []Declared{{Name: "t1", UID: "u1"}}}
	srv := newTestServer(t, map[string]Applier{KindTriggers: triggers, KindTriggerSources: &fakeApplier{}})

	if status, _ := call(t, srv, http.MethodDelete, "/internal/declared/triggers/acme/t1", configCommand, ""); status != http.StatusNoContent {
		t.Errorf("delete status %d", status)
	}
	if triggers.deleted != [2]string{"acme", "t1"} {
		t.Errorf("deleted %v", triggers.deleted)
	}

	status, body := call(t, srv, http.MethodGet, "/internal/declared/triggers/acme", configCommand, "")
	if status != http.StatusOK || triggers.listed != "acme" {
		t.Fatalf("list status %d tenant %q", status, triggers.listed)
	}
	var list struct{ Items []Declared }
	if err := json.Unmarshal([]byte(body), &list); err != nil || len(list.Items) != 1 || list.Items[0] != (Declared{Name: "t1", UID: "u1"}) {
		t.Errorf("list body %s", body)
	}

	if _, body := call(t, srv, http.MethodGet, "/internal/declared/triggersources/acme", configCommand, ""); !strings.Contains(body, `"items":[]`) {
		t.Errorf("an empty list is [], got %s", body)
	}
}

func TestControllerAdmitsOnlyTheConfigCommand(t *testing.T) {
	srv := newTestServer(t, map[string]Applier{KindAgents: &fakeApplier{}})
	for _, principal := range []string{"", "SYSTEM/keelgate-agents", "SERVICE/config", "HUMAN/config"} {
		if status, _ := call(t, srv, http.MethodGet, "/internal/declared/agents/acme", principal, ""); status != http.StatusForbidden {
			t.Errorf("principal %q: status %d, want 403", principal, status)
		}
	}
}

func TestControllerWithoutTokenIsUnauthorized(t *testing.T) {
	logger := logging.NewLoggerWithOutput(io.Discard)
	verifier := token.NewVerifier(context.Background(), "http://127.0.0.1:1/jwks", "keelgate", "keelgate-platform")
	c := NewController(verifier, logger, map[string]Applier{KindAgents: &fakeApplier{}})
	srv := httptest.NewServer(api.NewAPI(context.Background(), logger).Server(context.Background(), 0, "/", nil, c).Handler)
	t.Cleanup(srv.Close)
	if status, _ := call(t, srv, http.MethodGet, "/internal/declared/agents/acme", "", ""); status != http.StatusUnauthorized {
		t.Errorf("status %d, want 401", status)
	}
}

func TestControllerDeleteInUseIsConflict(t *testing.T) {
	envs := &fakeApplier{err: fmt.Errorf("delete environment %q: %w", "e1", ErrInUse)}
	srv := newTestServer(t, map[string]Applier{KindEnvironments: envs})

	status, body := call(t, srv, http.MethodDelete, "/internal/declared/environments/acme/e1", configCommand, "")
	if status != http.StatusConflict || !strings.Contains(body, `"code":"conflict"`) {
		t.Errorf("status %d: %s, want 409 conflict", status, body)
	}
}

// importedKind is a kind that an import can hold.
type importedKind struct {
	fakeApplier
	held     Holding
	released string
}

func (f *importedKind) Holder(context.Context, string, string) (Holding, error) { return f.held, nil }

func (f *importedKind) Release(_ context.Context, _, uids string) error {
	f.released = uids
	return nil
}

func (f *importedKind) Export(_ context.Context, _, id string) (Exported, error) {
	if id == "gone" {
		return Exported{}, ErrNoItem
	}
	return Exported{Name: id, Spec: json.RawMessage(`{"enabled":true}`)}, nil
}

func (f *importedKind) Change(_ context.Context, _, id string, change Change) (Changed, error) {
	return Changed{Before: Exported{Name: id}, After: Exported{Name: id, Spec: change.Request}}, nil
}

func TestImporterWritesOnlyItsItems(t *testing.T) {
	const importer = "SYSTEM/keelgate-agents"
	mine, sources := &importedKind{}, &fakeApplier{}
	logger := logging.NewLoggerWithOutput(io.Discard)
	c := NewController(nil, logger, map[string]Applier{KindTriggers: mine, KindTriggerSources: sources}).WithImporter("keelgate-agents")
	c.auth = claimsFromHeader
	srv := httptest.NewServer(api.NewAPI(context.Background(), logger).Server(context.Background(), 0, "/", nil, c).Handler)
	t.Cleanup(srv.Close)

	item := func(uid, terms string) string {
		return `{"tenant_id":"a","namespace":"n","name":"t","uid":"` + uid + `","spec":{}` + terms + `}`
	}
	const terms = `,"import":{"ceiling":["triggers:write"]}`
	for name, tc := range map[string]struct {
		method, path, body string
		held               Holding
		want               int
	}{
		"its item":                 {http.MethodPost, "/internal/declared/triggers", item("repository:1:triggers/t", terms), Holding{}, http.StatusOK},
		"an item without terms":    {http.MethodPost, "/internal/declared/triggers", item("repository:1:triggers/t", ""), Holding{}, http.StatusForbidden},
		"an item of a file":        {http.MethodPost, "/internal/declared/triggers", item("file-uid", terms), Holding{}, http.StatusForbidden},
		"a kind no import holds":   {http.MethodPost, "/internal/declared/triggersources", item("repository:1:triggersources/t", terms), Holding{}, http.StatusForbidden},
		"delete its item":          {http.MethodDelete, "/internal/declared/triggers/a/t", "", Holding{Exists: true, Source: SourceDeclared, UID: "repository:1:triggers/t"}, http.StatusNoContent},
		"delete an item of a file": {http.MethodDelete, "/internal/declared/triggers/a/t", "", Holding{Exists: true, Source: SourceDeclared, UID: "file-uid"}, http.StatusForbidden},
		"delete a source":          {http.MethodDelete, "/internal/declared/triggersources/a/t", "", Holding{}, http.StatusForbidden},
		"release an import":        {http.MethodPost, "/internal/declared/triggers/a/release", `{"uids":"repository:1:"}`, Holding{}, http.StatusNoContent},
		"release everything":       {http.MethodPost, "/internal/declared/triggers/a/release", `{"uids":"repository:"}`, Holding{}, http.StatusBadRequest},
		"export an item":           {http.MethodGet, "/internal/declared/triggers/a/id-1/export", "", Holding{}, http.StatusOK},
		"change an item":           {http.MethodPost, "/internal/declared/triggers/a/id-1/change", `{"request":{"name":"x"}}`, Holding{}, http.StatusOK},
		"export what is gone":      {http.MethodGet, "/internal/declared/triggers/a/gone/export", "", Holding{}, http.StatusNotFound},
		"export a source":          {http.MethodGet, "/internal/declared/triggersources/a/id-1/export", "", Holding{}, http.StatusNotFound},
		"release files":            {http.MethodPost, "/internal/declared/triggers/a/release", `{"uids":""}`, Holding{}, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			mine.held = tc.held
			if status, body := call(t, srv, tc.method, tc.path, importer, tc.body); status != tc.want {
				t.Errorf("status %d %s, want %d", status, body, tc.want)
			}
		})
	}
	if status, _ := call(t, srv, http.MethodGet, "/internal/declared/triggers/a/t", "SYSTEM/skills-service", ""); status != http.StatusForbidden {
		t.Errorf("another service = %d, want 403", status)
	}
	// Without an importer the service admits the config command alone.
	if status, _ := call(t, newTestServer(t, map[string]Applier{KindTriggers: mine}), http.MethodGet, "/internal/declared/triggers/a", importer, ""); status != http.StatusForbidden {
		t.Errorf("a service without an importer = %d, want 403", status)
	}
}
