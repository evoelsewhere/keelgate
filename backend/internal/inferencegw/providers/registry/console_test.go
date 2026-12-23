package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

// memConsole keeps console rows as PostgresStore does, with its events.
type memConsole struct {
	*memStore
	events []string
	inUse  []string
}

func newMemConsole() *memConsole {
	return &memConsole{memStore: &memStore{rows: map[string]Stored{}}}
}

func (m *memConsole) publish(t events.Type, st Stored) {
	body, _ := json.Marshal(providerEntity(st))
	m.events = append(m.events, string(t)+" "+string(body))
}

func (m *memConsole) Get(_ context.Context, name string) (Stored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.rows[name]
	if !ok {
		return Stored{}, inferencegw.ErrProviderNotFound
	}
	return st, nil
}

func (m *memConsole) Create(_ context.Context, _ Actor, st Stored) (Stored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.rows[st.Provider.Name]; ok {
		return Stored{}, inferencegw.ErrProviderExists
	}
	st.Generation = 1
	if st.SealedAPIKey != "" {
		now := time.Now()
		st.CredentialUpdatedAt = &now
	}
	m.rows[st.Provider.Name] = st
	m.publish(events.ProviderCreated, st)
	return st, nil
}

func (m *memConsole) locked(name string) (Stored, error) {
	st, ok := m.rows[name]
	switch {
	case !ok:
		return Stored{}, inferencegw.ErrProviderNotFound
	case !st.fromConsole():
		return Stored{}, declarative.ErrManagedByResource
	}
	return st, nil
}

func (m *memConsole) Update(_ context.Context, _ Actor, name string, version int64, decide func(Stored) (Change, error)) (Stored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	before, err := m.locked(name)
	if err != nil {
		return Stored{}, err
	}
	if version != 0 && version != before.Generation {
		return Stored{}, inferencegw.ErrProviderVersion
	}
	change, err := decide(before)
	if err != nil {
		return Stored{}, err
	}
	after := before
	after.Provider.Spec, after.Enabled = change.Spec, change.Enabled
	if change.SealedAPIKey == "" && len(events.Changed(providerEntity(before), providerEntity(after))) == 0 {
		return before, nil
	}
	if change.SealedAPIKey != "" {
		now := time.Now()
		after.SealedAPIKey, after.CredentialUpdatedAt = change.SealedAPIKey, &now
	}
	after.Generation++
	m.rows[name] = after
	m.publish(events.ProviderUpdated, after)
	return after, nil
}

func (m *memConsole) Remove(_ context.Context, _ Actor, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, err := m.locked(name)
	if err != nil {
		return err
	}
	if len(m.inUse) > 0 {
		return &inferencegw.ProviderInUseError{VirtualModels: m.inUse}
	}
	delete(m.rows, name)
	m.publish(events.ProviderDeleted, st)
	return nil
}

// syncBuffer is a log sink that goroutines share.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// consoleAPI is the Catalog API over a Console, as the gateway mounts it.
type consoleAPI struct {
	t        *testing.T
	handler  http.Handler
	registry *Registry
	router   *inferencegw.RoutingEngine
	log      *syncBuffer
	// responses collects every body the API answered.
	responses strings.Builder
}

func newConsoleAPI(t *testing.T, store interface {
	Store
	consoleStore
}, guard *httpclient.EndpointGuard, apiAuthoring bool) *consoleAPI {
	t.Helper()
	a := &consoleAPI{t: t, log: &syncBuffer{}}
	logger := logging.NewLoggerWithOutput(a.log)
	box := testBox(t)
	a.registry = New(store, "", time.Second, logger).WithConsole(box, guard)
	a.router = inferencegw.NewRoutingEngine(nil, nil, nil)
	controller := inferencegw.NewCatalogController(nil, a.router, NewConsole(store, box, guard, a.registry, logger),
		nil, nil, tokentest.Blocklist{}, nil, nil, "/v1", apiAuthoring, logger)
	mux := api.NewMux(context.Background(), logger)
	controller.Boot(mux)
	claims := personClaims("user-"+uuid.NewString()[:8], "tenant-"+uuid.NewString()[:8])
	a.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, span := otel.Tracer("console-test").Start(token.WithClaims(r.Context(), claims), "request")
		defer span.End()
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
	return a
}

// reload is what the registry's watch does after a change.
func (a *consoleAPI) reload() {
	a.t.Helper()
	conns, infos, err := a.registry.Load(a.t.Context())
	if err != nil {
		a.t.Fatal(err)
	}
	a.router.SetProviders(conns, infos)
	_, _ = a.router.ListModels(a.t.Context())
}

type answer struct {
	status int
	code   string
	data   map[string]any
	list   []map[string]any
	body   map[string]any
}

func (a *consoleAPI) call(method, path, body string) answer {
	a.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, httptest.NewRequest(method, path, reader))
	a.responses.WriteString(w.Body.String())
	out := answer{status: w.Code}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out.body); err != nil {
			a.t.Fatalf("%s %s answered %q", method, path, w.Body.String())
		}
	}
	out.code, _ = out.body["code"].(string)
	out.data, _ = out.body["data"].(map[string]any)
	if list, ok := out.body["data"].([]any); ok {
		for _, item := range list {
			row, _ := item.(map[string]any)
			out.list = append(out.list, row)
		}
	}
	return out
}

func (a *consoleAPI) want(got answer, status int, code string) answer {
	a.t.Helper()
	if got.status != status || got.code != code {
		a.t.Fatalf("answer = %d %q %v, want %d %q", got.status, got.code, got.body, status, code)
	}
	return got
}

// publicGuard refuses what the gateway refuses.
func publicGuard() *httpclient.EndpointGuard { return &httpclient.EndpointGuard{} }

func TestConsoleRequests(t *testing.T) {
	store := newMemConsole()
	a := newConsoleAPI(t, store, publicGuard(), true)
	a.want(a.call("POST", "/providers", `{"name":"a","preset":"anthropic"}`), 400, "invalid_request")
	for name, body := range map[string]string{
		"preset with an address": `{"name":"a","preset":"openai","api_key":"k-made-up","base_url":"https://x.test/v1"}`,
		"preset with apis":       `{"name":"a","preset":"openai","api_key":"k-made-up","apis":["messages"]}`,
		"no preset":              `{"name":"a","api_key":"k-made-up"}`,
		"bad name":               `{"name":"A b","preset":"anthropic","api_key":"k-made-up"}`,
		"no address":             `{"name":"a","preset":"compatible","apis":["messages"]}`,
		"http":                   `{"name":"a","preset":"compatible","apis":["responses"],"base_url":"http://x.test/v1"}`,
		"user info":              `{"name":"a","preset":"compatible","apis":["responses"],"base_url":"https://u:p@x.test/v1"}`,
		"query":                  `{"name":"a","preset":"compatible","apis":["responses"],"base_url":"https://x.test/v1?k=1"}`,
		"empty query":            `{"name":"a","preset":"compatible","apis":["responses"],"base_url":"https://x.test/v1?"}`,
		"fragment":               `{"name":"a","preset":"compatible","apis":["responses"],"base_url":"https://x.test/v1#"}`,
		"not an api":             `{"name":"a","preset":"compatible","apis":["nope"],"base_url":"https://x.test/v1"}`,
		"messages without v1":    `{"name":"a","preset":"compatible","apis":["messages"],"base_url":"https://x.test"}`,
		"key with a newline":     `{"name":"a","preset":"anthropic","api_key":"k-made\nup"}`,
	} {
		if got := a.call("POST", "/providers", body); got.status != 400 || got.code != "invalid_request" {
			t.Errorf("%s: %d %q", name, got.status, got.code)
		}
	}
	// A body that does not decode is not quoted back.
	got := a.want(a.call("POST", "/providers", `{"api_key": Zebra`), 400, "invalid_json")
	if strings.Contains(got.body["message"].(string), "Z") || got.body["details"] != nil {
		t.Errorf("a decode error quotes the body: %v", got.body)
	}

	created := a.want(a.call("POST", "/providers", `{"name":"anthropic","preset":"anthropic","api_key":"  sk-ant-made-up-1 "}`), 201, "")
	for key, want := range map[string]any{
		"name": "compatible:anthropic", "resource": "anthropic", "type": "compatible", "source": "api", "preset": "anthropic",
		"status": "pending", "enabled": true, "version": float64(1), "location": "https://api.anthropic.com/v1",
	} {
		if created.data[key] != want {
			t.Errorf("%s = %v, want %v", key, created.data[key], want)
		}
	}
	if created.data["credential_updated_at"] == nil || store.rows["anthropic"].SealedAPIKey == "" {
		t.Error("no key was stored")
	}
	// The list shows it before the registry has loaded it.
	listed := a.want(a.call("GET", "/providers", ""), 200, "")
	if len(listed.list) != 1 || listed.list[0]["status"] != "pending" || listed.body["api_authoring"] != true {
		t.Errorf("list = %v", listed.body)
	}
	a.want(a.call("POST", "/providers", `{"name":"anthropic","preset":"anthropic","api_key":"k-made-up"}`), 409, "resource_exists")

	openai := a.want(a.call("POST", "/providers", `{"name":"openai","preset":"openai","api_key":"k-made-up"}`), 201, "")
	if apis, _ := json.Marshal(openai.data["apis"]); string(apis) != `["chatCompletions","embeddings","responses"]` {
		t.Errorf("apis = %s", apis)
	}

	a.want(a.call("PUT", "/providers/anthropic", `{"version":7,"display_name":"A","enabled":true}`), 409, "version_conflict")
	a.want(a.call("PUT", "/providers/anthropic", `{"version":1,"display_name":"A"}`), 400, "invalid_request")
	a.want(a.call("PUT", "/providers/anthropic", `{"version":1,"enabled":true,"base_url":"https://x.test/v1","api_key":"k-made-up"}`), 400, "invalid_request")
	a.want(a.call("PUT", "/providers/nobody", `{"version":1,"enabled":true}`), 404, "not_found")
	off := a.want(a.call("PUT", "/providers/anthropic", `{"version":1,"display_name":"A","enabled":false}`), 200, "")
	if off.data["status"] != "disabled" || off.data["version"] != float64(2) {
		t.Errorf("disabled = %v", off.data)
	}
	events := len(store.events)
	same := a.want(a.call("PUT", "/providers/anthropic", `{"version":2,"display_name":"A","enabled":false}`), 200, "")
	if same.data["version"] != float64(2) || len(store.events) != events {
		t.Errorf("a change of nothing = %v, %d events", same.data, len(store.events)-events)
	}

	// A new address needs the key again.
	a.want(a.call("POST", "/providers", `{"name":"own","preset":"compatible","apis":["responses"],"base_url":"https://one.test/v1/","api_key":"k-made-up"}`), 201, "")
	a.want(a.call("PUT", "/providers/own", `{"version":1,"enabled":true,"base_url":"https://two.test/v1"}`), 400, "credential_required")
	a.want(a.call("PUT", "/providers/own", `{"version":1,"enabled":true,"base_url":"https://two.test/v1","api_key":""}`), 400, "credential_required")
	a.want(a.call("PUT", "/providers/own", `{"version":1,"enabled":true,"base_url":"https://one.test/v1"}`), 200, "")
	a.want(a.call("PUT", "/providers/own", `{"version":1,"enabled":true,"base_url":"https://two.test/v1","api_key":"k-made-up-2"}`), 200, "")

	a.want(a.call("PUT", "/providers/own/credential", `{}`), 400, "invalid_request")
	store.inUse = []string{"anthropic/claude-sonnet-4-6"}
	used := a.want(a.call("DELETE", "/providers/own", ""), 409, "provider_in_use")
	if names, _ := json.Marshal(used.body["details"]); string(names) != `{"virtual_models":["anthropic/claude-sonnet-4-6"]}` {
		t.Errorf("details = %s", names)
	}
	store.inUse = nil
	a.want(a.call("DELETE", "/providers/own", ""), 204, "")
	a.want(a.call("DELETE", "/providers/own", ""), 404, "not_found")

	// A declared provider is read only here.
	row := providerRow("filed", "https://a.test/v1")
	row.Source = inferencegw.ProviderSourceDeclared
	store.rows["filed"] = row
	a.want(a.call("PUT", "/providers/filed", `{"version":1,"enabled":true}`), 409, "managed_by_resource")
	a.want(a.call("PUT", "/providers/filed/credential", `{"api_key":"k-made-up"}`), 409, "managed_by_resource")
	a.want(a.call("DELETE", "/providers/filed", ""), 409, "managed_by_resource")
	a.want(a.call("POST", "/providers/filed/test", ""), 409, "managed_by_resource")
}

func TestConsoleRefusedWhenAuthoringDisabled(t *testing.T) {
	store := newMemConsole()
	a := newConsoleAPI(t, store, publicGuard(), false)
	for _, r := range [][2]string{
		{"POST", "/providers"}, {"PUT", "/providers/a"}, {"PUT", "/providers/a/credential"},
		{"DELETE", "/providers/a"}, {"POST", "/providers/test"}, {"POST", "/providers/a/test"},
	} {
		a.want(a.call(r[0], r[1], `{"name":"a","preset":"anthropic","api_key":"k-made-up"}`), 403, "api_authoring_disabled")
	}
	if len(store.rows) != 0 {
		t.Error("a refused write reached the store")
	}
	if got := a.want(a.call("GET", "/providers", ""), 200, ""); got.body["api_authoring"] != false {
		t.Errorf("list = %v", got.body)
	}
}

func TestConsoleConnectionTest(t *testing.T) {
	var path, auth, xKey string
	status, body := http.StatusOK, `{"data":[{"id":"a"},{"id":"b"}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth, xKey = r.URL.String(), r.Header.Get("Authorization"), r.Header.Get("X-Api-Key")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	guard := &httpclient.EndpointGuard{AllowPrivate: true, Check: func(netip.Addr) error { return nil }}
	a := newConsoleAPI(t, newMemConsole(), guard, true)
	probe := func(apis, url string) map[string]any {
		t.Helper()
		got := a.want(a.call("POST", "/providers/test",
			`{"preset":"compatible","apis":[`+apis+`],"base_url":"`+url+`","api_key":"k-made-up"}`), 200, "")
		return got.data
	}

	if got := probe(`"chatCompletions"`, server.URL+"/v1"); got["result"] != "ok" || got["model_count"] != float64(2) ||
		got["status_code"] != nil || path != "/v1/models" || auth != "Bearer k-made-up" || xKey != "" {
		t.Errorf("ok = %v, path %q, auth %q", got, path, auth)
	}
	if got := probe(`"messages"`, server.URL+"/v1"); got["result"] != "ok" || xKey != "k-made-up" || auth != "" ||
		path != "/v1/models?limit=1000" {
		t.Errorf("messages = %v, path %q", got, path)
	}
	for _, tc := range []struct {
		status int
		body   string
		result string
	}{
		{401, `{"error":"bad key k-made-up"}`, "key_refused"},
		{403, ``, "key_refused"},
		{404, ``, "no_model_list"},
		{405, ``, "no_model_list"},
		{500, `k-made-up`, "unexpected_answer"},
		{200, `<html>`, "unexpected_answer"},
		{200, `{}`, "unexpected_answer"},
	} {
		status, body = tc.status, tc.body
		got := probe(`"responses"`, server.URL+"/v1")
		wantStatus := any(nil)
		if tc.result == "unexpected_answer" {
			wantStatus = float64(tc.status)
		}
		if got["result"] != tc.result || got["status_code"] != wantStatus || got["model_count"] != nil {
			t.Errorf("%d %q = %v", tc.status, tc.body, got)
		}
	}
	server.Close()
	if got := probe(`"responses"`, server.URL+"/v1"); got["result"] != "unreachable" {
		t.Errorf("a closed server = %v", got)
	}

	refused := newConsoleAPI(t, newMemConsole(), publicGuard(), true)
	for _, url := range []string{"https://127.0.0.1:9/v1", "https://localhost:9/v1", "https://10.0.0.1/v1",
		"https://169.254.169.254/v1", "https://[::ffff:127.0.0.1]:9/v1", "http://example.com/v1"} {
		got := refused.want(refused.call("POST", "/providers/test",
			`{"preset":"compatible","apis":["responses"],"base_url":"`+url+`"}`), 200, "")
		if got.data["result"] != "address_refused" {
			t.Errorf("%s = %v", url, got.data)
		}
	}
	if strings.Contains(a.log.String()+a.responses.String(), "k-made-up") {
		t.Error("the key was logged or answered")
	}
}

func TestProbeSavedUsesTheStoredKeyAndAddress(t *testing.T) {
	var auth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()
	store := newMemConsole()
	a := newConsoleAPI(t, store, &httpclient.EndpointGuard{AllowPrivate: true, Check: func(netip.Addr) error { return nil }}, true)
	a.want(a.call("POST", "/providers", `{"name":"own","preset":"compatible","apis":["responses"],"base_url":"`+server.URL+`/v1","api_key":"stored-made-up"}`), 201, "")

	// An address in the request is ignored.
	got := a.want(a.call("POST", "/providers/own/test", `{"base_url":"https://elsewhere.test/v1"}`), 200, "")
	if got.data["result"] != "ok" || got.data["model_count"] != float64(0) || auth != "Bearer stored-made-up" {
		t.Errorf("stored key = %v, auth %q", got.data, auth)
	}
	a.want(a.call("POST", "/providers/own/test", `{"api_key":"new-made-up"}`), 200, "")
	if auth != "Bearer new-made-up" {
		t.Errorf("new key, auth %q", auth)
	}
	a.want(a.call("POST", "/providers/own/test", ""), 200, "")
	a.want(a.call("POST", "/providers/nobody/test", ""), 404, "not_found")

	row := store.rows["own"]
	row.SealedAPIKey, _ = testBox(t).Seal(secretbox.ProviderAPIKeyPlace("other"), []byte("x"))
	store.rows["own"] = row
	unreadable := a.want(a.call("POST", "/providers/own/test", ""), 400, "credential_required")
	if unreadable.body["message"] != "the credential cannot be read; enter it again" {
		t.Errorf("message = %v", unreadable.body["message"])
	}
}

// A compatible test that names no API reports what the endpoint serves.
func TestConsoleConnectionTestDetects(t *testing.T) {
	var posted []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/models" && r.URL.Query().Get("output_modalities") == "decisions":
			_, _ = w.Write([]byte(`{"data":[{"id":"jev","architecture":{"output_modalities":["decisions"]}},
				{"id":"chatty","architecture":{"output_modalities":["text"]}}]}`))
		case r.URL.Path == "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"chatty"}]}`))
		case r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			posted = append(posted, r.URL.Path+" "+string(body))
			switch r.URL.Path {
			case "/v1/chat/completions":
				w.WriteHeader(http.StatusBadRequest)
			case "/v1/embeddings":
				w.WriteHeader(http.StatusUnprocessableEntity)
			case "/v1/responses":
				w.WriteHeader(http.StatusOK)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}
	}))
	defer server.Close()
	guard := &httpclient.EndpointGuard{AllowPrivate: true, Check: func(netip.Addr) error { return nil }}
	a := newConsoleAPI(t, newMemConsole(), guard, true)

	got := a.want(a.call("POST", "/providers/test", `{"preset":"compatible","base_url":"`+server.URL+`/v1"}`), 200, "").data
	encoded, _ := json.Marshal(got)
	// /systemone answers 404 here, but the model list marks a decision model.
	want := `{"apis":["chatCompletions","embeddings","systemone"],"decision_models":["jev"],"model_count":1,"result":"ok"}`
	if string(encoded) != want {
		t.Errorf("detected = %s, want %s", encoded, want)
	}
	for _, p := range posted {
		if !strings.HasSuffix(p, " {}") {
			t.Errorf("a probe sent more than an empty object: %q", p)
		}
	}
	posted = nil
	a.want(a.call("POST", "/providers/test", `{"preset":"compatible","apis":["responses"],"base_url":"`+server.URL+`/v1"}`), 200, "")
	if len(posted) != 0 {
		t.Errorf("a test that names its APIs probed %v", posted)
	}
}

func TestConsoleDecisionModels(t *testing.T) {
	a := newConsoleAPI(t, newMemConsole(), &httpclient.EndpointGuard{AllowPrivate: true, Check: func(netip.Addr) error { return nil }}, true)
	create := a.want(a.call("POST", "/providers",
		`{"name":"local","preset":"compatible","base_url":"http://models.test/v1","apis":["chatCompletions","systemone"],"decision_models":[" clef ","clef",""]}`), 201, "")
	models := func(data map[string]any) string {
		b, _ := json.Marshal(data["decision_models"])
		return string(b)
	}
	if got := models(create.data); got != `["clef"]` {
		t.Errorf("created = %s", got)
	}
	version := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	kept := a.want(a.call("PUT", "/providers/local",
		`{"version":`+version(create.data["version"])+`,"display_name":"Local","enabled":true}`), 200, "")
	if got := models(kept.data); got != `["clef"]` {
		t.Errorf("an update that names none = %s", got)
	}
	cleared := a.want(a.call("PUT", "/providers/local",
		`{"version":`+version(kept.data["version"])+`,"display_name":"Local","enabled":true,"decision_models":[]}`), 200, "")
	if got := models(cleared.data); got != `null` {
		t.Errorf("cleared = %s", got)
	}
	// Without systemone there is nothing to name decision models for.
	a.want(a.call("POST", "/providers",
		`{"name":"chat","preset":"compatible","base_url":"http://models.test/v1","apis":["chatCompletions"],"decision_models":["clef"]}`), 400, "invalid_request")
	a.want(a.call("POST", "/providers",
		`{"name":"oa","preset":"openai","api_key":"k","decision_models":["clef"]}`), 400, "invalid_request")
}
