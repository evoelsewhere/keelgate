package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/azure"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/bedrock"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/compatible"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw/providers/vertexai"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const ns = dv1.SystemNamespace

var discard = logging.NewLoggerWithOutput(io.Discard)

const fakeServiceAccount = `{"type":"service_account","project_id":"p","private_key_id":"k",
"private_key":"-----BEGIN PRIVATE KEY-----\nMIIB\n-----END PRIVATE KEY-----\n",
"client_email":"sa@p.iam.gserviceaccount.com","client_id":"1","token_uri":"https://oauth2.googleapis.com/token"}`

func resource(name string, spec ip.Spec) *ip.InferenceProvider {
	return &ip.InferenceProvider{ObjectMeta: dv1.ObjectMeta{Namespace: ns, Name: name}, Spec: spec}
}

// secretFiles is one Secret of the credential directory: a file per key.
type secretFiles struct {
	name string
	data map[string]string
}

func secret(name string, data map[string]string) secretFiles { return secretFiles{name, data} }

// memStore is a Store in memory.
type memStore struct {
	mu       sync.Mutex
	rows     map[string]Stored
	statuses int
}

func (m *memStore) List(context.Context) ([]Stored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Stored
	for _, k := range slices.Sorted(maps.Keys(m.rows)) {
		out = append(out, m.rows[k])
	}
	return out, nil
}

func (m *memStore) Upsert(_ context.Context, s Stored) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.rows[s.Provider.Name]
	before, _ := json.Marshal(old.Provider.Spec)
	after, _ := json.Marshal(s.Provider.Spec)
	changed := !ok || old.UID != s.UID || !bytes.Equal(before, after)
	if !changed {
		s.Provider.Status = old.Provider.Status
	}
	m.rows[s.Provider.Name] = s
	return changed, nil
}

func (m *memStore) Delete(_ context.Context, name string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.rows[name]
	delete(m.rows, name)
	return ok, nil
}

func (m *memStore) SetStatus(_ context.Context, name string, status ip.Status) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	row := m.rows[name]
	row.Provider.Status = status
	m.rows[name] = row
	m.statuses++
	return nil
}

func (m *memStore) status(name string) ip.Status { return m.rows[name].Provider.Status }

// hermeticAWS keeps the host's AWS settings out of the connectors a test
// builds. Bedrock loads the default AWS config, which honours AWS_PROFILE and
// the shared config files; `make test` exports .env, which may set AWS_PROFILE,
// and a profile the SDK cannot resolve fails the build. The test must not
// depend on any of that.
//
// It uses t.Setenv, so tests that call it (directly or via newWatcher) must
// not call t.Parallel.
func hermeticAWS(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
}

// newWatcher returns a Registry over the providers and credential files given.
func newWatcher(t *testing.T, objs ...any) (*Registry, *memStore) {
	t.Helper()
	hermeticAWS(t)
	store := &memStore{rows: map[string]Stored{}}
	dir := t.TempDir()
	for _, o := range objs {
		switch v := o.(type) {
		case *ip.InferenceProvider:
			store.rows[v.Name] = Stored{Provider: *v, UID: "uid-" + v.Name, Generation: 1}
		case secretFiles:
			if err := os.MkdirAll(filepath.Join(dir, v.name), 0o755); err != nil {
				t.Fatal(err)
			}
			for k, val := range v.data {
				if err := os.WriteFile(filepath.Join(dir, v.name, k), []byte(val), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	return New(store, dir, 0, discard), store
}

func TestLoadBuildsEveryType(t *testing.T) {
	w, _ := newWatcher(t,
		resource("aus", ip.Spec{Type: ip.TypeBedrock, Bedrock: &ip.Bedrock{
			Region: "ap-southeast-2", Credentials: &ip.BedrockCredentials{SecretRef: ip.SecretNameRef{Name: "aws"}},
		}}),
		resource("irsa", ip.Spec{Type: ip.TypeBedrock, Bedrock: &ip.Bedrock{Region: "us-west-2", AssumeRoleARN: "arn:aws:iam::123456789012:role/b"}}),
		resource("gcp", ip.Spec{Type: ip.TypeVertexAI, VertexAI: &ip.VertexAI{
			ProjectID: "p", Location: "us-central1", CredentialsSecretRef: &ip.SecretKeyRef{Name: "gcp", Key: "key.json"},
		}}),
		resource("eastus", ip.Spec{Type: ip.TypeAzure, Azure: &ip.Azure{
			Endpoint: "https://r.openai.azure.com", APIVersion: "2024-10-21", APIKeySecretRef: ip.SecretKeyRef{Name: "az", Key: "apiKey"},
		}}),
		resource("openrouter", ip.Spec{Type: ip.TypeCompatible, Compatible: &ip.Compatible{
			BaseURL: "https://openrouter.ai/api/v1", APIs: []ip.API{ip.APIChatCompletions, ip.APIMessages},
			APIKeySecretRef: &ip.SecretKeyRef{Name: "openrouter", Key: "apiKey"},
		}}),
		secret("aws", map[string]string{"accessKeyID": "AKIA", "secretAccessKey": "s"}),
		secret("gcp", map[string]string{"key.json": fakeServiceAccount}),
		secret("az", map[string]string{"apiKey": "k"}),
		secret("openrouter", map[string]string{"apiKey": "k"}),
	)
	connectors, infos, _ := w.Load(context.Background())

	checks := map[inferencegw.ProviderName]func(inferencegw.ProviderConnector) bool{
		"bedrock:aus":           func(c inferencegw.ProviderConnector) bool { _, ok := c.(*bedrock.Connector); return ok },
		"bedrock:irsa":          func(c inferencegw.ProviderConnector) bool { _, ok := c.(*bedrock.Connector); return ok },
		"vertexai:gcp":          func(c inferencegw.ProviderConnector) bool { _, ok := c.(*vertexai.Connector); return ok },
		"azure:eastus":          func(c inferencegw.ProviderConnector) bool { _, ok := c.(*azure.Connector); return ok },
		"compatible:openrouter": func(c inferencegw.ProviderConnector) bool { _, ok := c.(*compatible.Connector); return ok },
	}
	for name, check := range checks {
		if c, ok := connectors[name]; !ok || !check(c) || c.Name() != name {
			t.Errorf("%s: connector %T", name, connectors[name])
		}
	}
	modes := map[inferencegw.ProviderName]string{}
	for _, info := range infos {
		modes[info.Name] = info.CredentialMode
	}
	if modes["bedrock:aus"] != inferencegw.CredentialModeSecret || modes["bedrock:irsa"] != inferencegw.CredentialModeWorkloadIdentity {
		t.Errorf("credential modes = %v", modes)
	}
}

func TestLoadReportsFailuresOnStatus(t *testing.T) {
	cases := []struct {
		name   string
		spec   ip.Spec
		reason string
	}{
		{"no-secret", ip.Spec{Type: ip.TypeCompatible, Compatible: &ip.Compatible{
			BaseURL: "https://x/v1", APIs: []ip.API{ip.APIChatCompletions}, APIKeySecretRef: &ip.SecretKeyRef{Name: "absent", Key: "k"},
		}}, reasonSecretNotFound},
		{"no-key", ip.Spec{Type: ip.TypeBedrock, Bedrock: &ip.Bedrock{
			Region: "us-east-1", Credentials: &ip.BedrockCredentials{SecretRef: ip.SecretNameRef{Name: "partial"}},
		}}, reasonSecretKeyNotFound},
		{"escapes", ip.Spec{Type: ip.TypeAzure, Azure: &ip.Azure{
			Endpoint: "https://r", APIVersion: "v", APIKeySecretRef: ip.SecretKeyRef{Name: "../plain", Key: "apiKey"},
		}}, reasonSecretNotFound},
		{"bad-messages-url", ip.Spec{Type: ip.TypeCompatible, Compatible: &ip.Compatible{
			BaseURL: "https://x/api", APIs: []ip.API{ip.APIMessages},
		}}, reasonInvalidSpec},
		{"no-block", ip.Spec{Type: ip.TypeBedrock}, reasonInvalidSpec},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, store := newWatcher(t, resource(tc.name, tc.spec), secret("partial", map[string]string{"accessKeyID": "x"}))
			connectors, infos, _ := w.Load(context.Background())
			if len(connectors) != 0 || len(infos) != 1 || infos[0].BuildError == "" {
				t.Fatalf("connectors = %v, infos = %+v", connectors, infos)
			}
			got := store.status(tc.name)
			cond := dv1.FindCondition(got.Conditions, conditionLoaded)
			if got.Phase != ip.PhaseInvalid || cond == nil || cond.Reason != tc.reason {
				t.Errorf("status = %+v", got)
			}
		})
	}
}

func TestLoadMarksReadyAndWritesOnlyChanges(t *testing.T) {
	w, store := newWatcher(t, resource("vllm", ip.Spec{Type: ip.TypeCompatible, Compatible: &ip.Compatible{
		BaseURL: "https://vllm/v1", APIs: []ip.API{ip.APIChatCompletions},
	}}))
	w.Load(context.Background())
	got := store.status("vllm")
	if got.Phase != ip.PhaseReady || got.ProviderName != "compatible:vllm" {
		t.Fatalf("status = %+v", got)
	}
	writes := store.statuses
	w.Load(context.Background())
	if store.statuses != writes {
		t.Error("an unchanged status was written again")
	}
}

func TestSecretFilesAreTrimmedAndStayInTheDirectory(t *testing.T) {
	w, _ := newWatcher(t, secret("key", map[string]string{"apiKey": "k\n", "crlf": "c\r\n", "blank": "\n"}))
	for key, want := range map[string]string{"apiKey": "k", "crlf": "c"} {
		if got, err := w.secret(context.Background(), "key", key); err != nil || got != want {
			t.Errorf("%s = %q, %v, want %q", key, got, err, want)
		}
	}
	for _, c := range [][2]string{{"key", "blank"}, {"key", "absent"}, {"absent", "k"}, {"..", "x"}, {"key", "../key/apiKey"}, {"", "k"}} {
		if _, err := w.secret(context.Background(), c[0], c[1]); err == nil {
			t.Errorf("secret(%q, %q) read a value", c[0], c[1])
		}
	}
}

func TestApplierStoresValidatesAndSignals(t *testing.T) {
	w, store := newWatcher(t)
	a := NewApplier(store, w)
	spec := `{"type":"compatible","compatible":{"baseURL":"https://vllm/v1","apis":["chatCompletions"]}}`
	res, err := a.Apply(context.Background(), declarative.Item{TenantID: "_platform", Namespace: ns, Name: "vllm", UID: "u1", Generation: 3, Spec: []byte(spec), Repository: "github.com/a/b"})
	if err != nil || res.Outcome != declarative.OutcomeProjected || !res.Ready || res.ID != "compatible:vllm" {
		t.Fatalf("Apply = %+v, %v", res, err)
	}
	select {
	case <-w.changed:
	default:
		t.Error("a new provider did not signal the registry")
	}
	// The same spec again signals nothing.
	if _, err := a.Apply(context.Background(), declarative.Item{TenantID: "_platform", Namespace: ns, Name: "vllm", UID: "u1", Generation: 4, Spec: []byte(spec)}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-w.changed:
		t.Error("an unchanged resync signalled a rebuild")
	default:
	}

	// A spec that breaks a rule is Invalid and stores nothing.
	bad, _ := a.Apply(context.Background(), declarative.Item{TenantID: "_platform", Namespace: ns, Name: "bad", UID: "u2", Spec: []byte(`{"type":"azure"}`)})
	if bad.Outcome != declarative.OutcomeInvalid || !strings.Contains(bad.Message, "azure") {
		t.Errorf("bad spec = %+v", bad)
	}
	if _, ok := store.rows["bad"]; ok {
		t.Error("an invalid spec was stored")
	}

	items, _ := a.List(context.Background(), "_platform")
	if len(items) != 1 || items[0].Name != "vllm" || items[0].UID != "u1" {
		t.Errorf("List = %+v", items)
	}
	if err := a.Delete(context.Background(), "_platform", "vllm"); err != nil {
		t.Fatal(err)
	}
	if err := a.Delete(context.Background(), "_platform", "vllm"); err != nil {
		t.Errorf("deleting a missing provider: %v", err)
	}
	if len(store.rows) != 0 {
		t.Error("the provider is still stored")
	}
}

type recordingSink struct {
	sets chan []inferencegw.ProviderInfo
}

func (s recordingSink) SetProviders(_ map[inferencegw.ProviderName]inferencegw.ProviderConnector, infos []inferencegw.ProviderInfo) {
	s.sets <- infos
}

func (s recordingSink) ListModels(context.Context) ([]inferencegw.ProviderModel, error) {
	return nil, nil
}

func TestRunReloadsWhenTheApplierSignals(t *testing.T) {
	w, store := newWatcher(t)
	w.poll = time.Hour
	sink := recordingSink{sets: make(chan []inferencegw.ProviderInfo, 4)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx, sink) }()

	a := NewApplier(store, w)
	if _, err := a.Apply(ctx, declarative.Item{TenantID: "_platform", Namespace: ns, Name: "vllm", UID: "u", Spec: []byte(`{"type":"compatible","compatible":{"baseURL":"https://vllm/v1","apis":["chatCompletions"]}}`)}); err != nil {
		t.Fatal(err)
	}
	select {
	case infos := <-sink.sets:
		if len(infos) != 1 || infos[0].Name != "compatible:vllm" {
			t.Errorf("infos = %+v", infos)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the registry did not reload after the Applier signalled")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRunReloadsWhenAnotherReplicaChangesTheStore(t *testing.T) {
	w, store := newWatcher(t)
	w.poll = 10 * time.Millisecond
	sink := recordingSink{sets: make(chan []inferencegw.ProviderInfo, 4)}
	ctx := t.Context()
	go func() { _ = w.Run(ctx, sink) }()
	// Another replica's write: the store changes and no signal reaches this
	// one. Each round adds a provider, so the version moves after Run took its
	// first reading whenever that was.
	for i := range 100 {
		name := fmt.Sprintf("late%d", i)
		store.put(Stored{Provider: *resource(name, ip.Spec{Type: ip.TypeCompatible, Compatible: &ip.Compatible{BaseURL: "https://x/v1", APIs: []ip.API{ip.APIChatCompletions}}}), UID: name})
		select {
		case <-sink.sets:
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatal("a change another replica made was not picked up")
}

// outageStore is a store whose database can be taken away.
type outageStore struct {
	*memStore
	down atomic.Bool
}

var errDatabaseDown = errors.New("connection refused")

func (s *outageStore) List(ctx context.Context) ([]Stored, error) {
	if s.down.Load() {
		return nil, errDatabaseDown
	}
	return s.memStore.List(ctx)
}

func (s *outageStore) Version(ctx context.Context) (string, error) {
	if s.down.Load() {
		return "", errDatabaseDown
	}
	return s.memStore.Version(ctx)
}

func newOutage(t *testing.T) (*Registry, *outageStore) {
	t.Helper()
	w, store := newWatcher(t, resource("vllm", ip.Spec{Type: ip.TypeCompatible, Compatible: &ip.Compatible{BaseURL: "https://vllm/v1", APIs: []ip.API{ip.APIChatCompletions}}}))
	outage := &outageStore{memStore: store}
	w.store = outage
	w.poll = 10 * time.Millisecond
	return w, outage
}

func TestRunKeepsTheProvidersWhenAPollFails(t *testing.T) {
	w, store := newOutage(t)
	if _, _, err := w.Load(context.Background()); err != nil {
		t.Fatalf("Load: %v", err)
	}
	sink := recordingSink{sets: make(chan []inferencegw.ProviderInfo, 64)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = w.Run(ctx, sink) }()
	time.Sleep(50 * time.Millisecond)

	store.down.Store(true)
	// Long enough for several polls, each with its debounce.
	time.Sleep(3 * reloadDebounce)
	store.down.Store(false)
	time.Sleep(3 * reloadDebounce)

	// A reload that began during the outage may run after it, with the same set.
	for {
		select {
		case infos := <-sink.sets:
			if len(infos) != 1 {
				t.Errorf("the router was given %d providers, want the loaded one kept", len(infos))
			}
		default:
			return
		}
	}
}

// A gateway that starts during an outage loads its providers once the database
// answers.
func TestRunRepeatsAFailedFirstLoad(t *testing.T) {
	w, store := newOutage(t)
	store.down.Store(true)
	if _, _, err := w.Load(context.Background()); !errors.Is(err, errDatabaseDown) {
		t.Fatalf("Load = %v, want the store's error", err)
	}
	store.down.Store(false) // the database answers before Run takes its first look
	sink := recordingSink{sets: make(chan []inferencegw.ProviderInfo, 64)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = w.Run(ctx, sink) }()

	select {
	case infos := <-sink.sets:
		if len(infos) != 1 {
			t.Errorf("providers = %+v, want the stored one", infos)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the providers were never loaded")
	}
}

// stubLister lists fixed models with an optional error.
type stubLister struct {
	inferencegw.ProviderConnector
	models []inferencegw.ProviderModel
	err    error
}

func (s stubLister) Name() inferencegw.ProviderName { return "compatible:x" }
func (s stubLister) ListModels(context.Context) ([]inferencegw.ProviderModel, error) {
	return s.models, s.err
}

func TestModelListFiltersAndKeepsDiscoveryErrors(t *testing.T) {
	stub := stubLister{models: []inferencegw.ProviderModel{{ModelID: "a"}, {ModelID: "b"}}}
	got, err := withModelList(stub, []string{"b"}).ListModels(context.Background())
	if err != nil || len(got) != 1 || got[0].ModelID != "b" {
		t.Errorf("filtered = %+v, %v", got, err)
	}

	stub = stubLister{err: errors.New("list models: 401")}
	got, err = withModelList(stub, []string{"vendor/m"}).ListModels(context.Background())
	if err == nil || len(got) != 1 || got[0].ModelID != "vendor/m" || got[0].Family != "vendor" {
		t.Errorf("fallback = %+v, %v; want the declared model and the error", got, err)
	}
}

func TestSystemOneOnlyProviderOffersDecisionModels(t *testing.T) {
	list := `{"models":[{"name":"jev-latest"},{"name":"clef"}]}`
	cases := []struct {
		name    string
		models  []string
		listing bool
		want    []string
	}{
		{"discovered", nil, true, []string{"jev-latest", "clef"}},
		{"spec.models limits discovery", []string{"clef"}, true, []string{"clef"}},
		{"spec.models is the catalog without a model list", []string{"laya-1"}, false, []string{"laya-1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !tc.listing || r.URL.Path != "/v1/models" {
					http.NotFound(w, r)
					return
				}
				_, _ = io.WriteString(w, list)
			}))
			t.Cleanup(srv.Close)
			w, _ := newWatcher(t, resource("ts", ip.Spec{Type: ip.TypeCompatible, Models: tc.models, Compatible: &ip.Compatible{
				BaseURL: srv.URL + "/v1", APIs: []ip.API{ip.APISystemOne},
			}}))
			connectors, _, _ := w.Load(context.Background())
			conn, ok := connectors["compatible:ts"]
			if !ok {
				t.Fatalf("connectors = %v", connectors)
			}
			models, _ := conn.ListModels(context.Background())
			var ids []string
			for _, m := range models {
				ids = append(ids, m.ModelID)
				if !slices.Equal(m.Capabilities, []inferencegw.ModelCapability{inferencegw.CapabilityDecision}) || len(m.Dialects) != 0 {
					t.Errorf("%s: capabilities = %v, dialects = %v", m.ModelID, m.Capabilities, m.Dialects)
				}
			}
			if !slices.Equal(ids, tc.want) {
				t.Errorf("models = %v, want %v", ids, tc.want)
			}
		})
	}
}

func TestMixedProviderDecisionModelsAndSpecModels(t *testing.T) {
	cases := []struct {
		name   string
		models []string
		want   map[string]inferencegw.ModelCapability
	}{
		{
			"every model", nil,
			map[string]inferencegw.ModelCapability{"gpt": inferencegw.CapabilityChat, "jev": inferencegw.CapabilityDecision, "clef": inferencegw.CapabilityDecision},
		},
		{
			"spec.models limits chat and decision models alike", []string{"gpt", "clef"},
			map[string]inferencegw.ModelCapability{"gpt": inferencegw.CapabilityChat, "clef": inferencegw.CapabilityDecision},
		},
		{
			"spec.models naming only an unlisted decision model", []string{"clef"},
			map[string]inferencegw.ModelCapability{"clef": inferencegw.CapabilityDecision},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path != "/v1/models" {
					http.NotFound(w, r)
					return
				}
				if r.URL.Query().Get("output_modalities") == "decisions" {
					_, _ = io.WriteString(w, `{"data":[{"id":"jev","architecture":{"output_modalities":["decisions"]}}]}`)
					return
				}
				_, _ = io.WriteString(w, `{"data":[{"id":"gpt"}]}`)
			}))
			t.Cleanup(srv.Close)
			w, _ := newWatcher(t, resource("or", ip.Spec{Type: ip.TypeCompatible, Models: tc.models, Compatible: &ip.Compatible{
				BaseURL: srv.URL + "/v1", APIs: []ip.API{ip.APIChatCompletions, ip.APISystemOne}, DecisionModels: []string{"clef"},
			}}))
			connectors, _, _ := w.Load(context.Background())
			conn, ok := connectors["compatible:or"]
			if !ok {
				t.Fatalf("connectors = %v", connectors)
			}
			models, err := conn.ListModels(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]inferencegw.ModelCapability{}
			for _, m := range models {
				if len(m.Capabilities) != 1 {
					t.Fatalf("%s capabilities = %v", m.ModelID, m.Capabilities)
				}
				got[m.ModelID] = m.Capabilities[0]
			}
			if !maps.Equal(got, tc.want) {
				t.Errorf("models = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCompatibleHeaders(t *testing.T) {
	const secretValue = "s3cret-header-value"
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"m","object":"model"}]}`)
	}))
	t.Cleanup(srv.Close)
	inline := "acme"
	spec := func(headers ...ip.Header) ip.Spec {
		return ip.Spec{Type: ip.TypeCompatible, Compatible: &ip.Compatible{
			BaseURL: srv.URL + "/v1", APIs: []ip.API{ip.APIChatCompletions}, Headers: headers,
		}}
	}
	w, store := newWatcher(t,
		resource("ok", spec(
			ip.Header{Name: "X-Org", Value: &inline},
			ip.Header{Name: "X-Token", ValueFrom: &ip.SecretKeyRef{Name: "hdr", Key: "token"}},
		)),
		resource("auth", spec(ip.Header{Name: "AUTHORIZATION", Value: &inline})),
		resource("apikey", spec(ip.Header{Name: "X-Api-Key", Value: &inline})),
		resource("nokey", spec(ip.Header{Name: "X-Token", ValueFrom: &ip.SecretKeyRef{Name: "hdr", Key: "absent"}})),
		resource("both", spec(ip.Header{Name: "X-A", Value: &inline, ValueFrom: &ip.SecretKeyRef{Name: "hdr", Key: "token"}})),
		secret("hdr", map[string]string{"token": secretValue}),
	)
	var logs bytes.Buffer
	w.logger = logging.NewLoggerWithOutput(&logs)
	connectors, infos, _ := w.Load(context.Background())

	conn, ok := connectors["compatible:ok"]
	if !ok {
		t.Fatalf("connectors = %v", connectors)
	}
	if _, err := conn.ListModels(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got.Get("X-Org") != "acme" || got.Get("X-Token") != secretValue {
		t.Errorf("upstream headers = %v", got)
	}
	for _, name := range []string{"auth", "apikey", "both"} {
		if _, ok := connectors[inferencegw.ProviderName("compatible:"+name)]; ok {
			t.Errorf("%s: built a connector", name)
		}
	}

	reasons := map[string]string{"ok": reasonLoaded, "auth": reasonInvalidSpec, "apikey": reasonInvalidSpec, "both": reasonInvalidSpec, "nokey": reasonSecretKeyNotFound}
	for name, reason := range reasons {
		p := store.rows[name].Provider
		cond := dv1.FindCondition(p.Status.Conditions, conditionLoaded)
		if cond == nil || cond.Reason != reason {
			t.Errorf("%s: status = %+v, want reason %s", name, p.Status, reason)
		}
		if strings.Contains(fmt.Sprintf("%+v", p.Status), secretValue) {
			t.Errorf("%s: status carries a header value", name)
		}
	}
	if strings.Contains(fmt.Sprintf("%+v", infos), secretValue) {
		t.Error("ProviderInfo carries a header value")
	}
	// Logs from loading every provider, including the InvalidSpec and
	// SecretKeyNotFound paths.
	if strings.Contains(logs.String(), secretValue) {
		t.Errorf("logs carry a header value: %s", logs.String())
	}
	// The connector's own logs while it calls the upstream.
	if conn, ok := connectors["compatible:ok"]; ok {
		_, _ = conn.ListModels(context.Background())
	}
	if strings.Contains(logs.String(), secretValue) {
		t.Error("logs carry a header value after a model list")
	}
}

func (m *memStore) Version(context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fmt.Sprint(len(m.rows)), nil
}

// put stores a row as another replica's write would.
func (m *memStore) put(s Stored) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[s.Provider.Name] = s
}
