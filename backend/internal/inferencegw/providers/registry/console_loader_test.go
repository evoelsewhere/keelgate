package registry

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

const testKey = "sk-test-Qm7Rz2Kv9TbWx4Yd8"

func testBox(t *testing.T) *secretbox.Box {
	t.Helper()
	box, err := secretbox.New(bytes.Repeat([]byte{3}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return box
}

// openGuard lets a test reach its local server.
func openGuard() *httpclient.EndpointGuard {
	return &httpclient.EndpointGuard{Check: func(netip.Addr) error { return nil }}
}

func sealedRow(t *testing.T, name, baseURL, key string) Stored {
	t.Helper()
	row := consoleRow(name, "")
	row.Provider.Spec.Compatible.BaseURL = baseURL
	row.Generation = 1
	if key != "" {
		sealed, err := testBox(t).Seal(secretbox.ProviderAPIKeyPlace(name), []byte(key))
		if err != nil {
			t.Fatal(err)
		}
		row.SealedAPIKey = sealed
	}
	return row
}

func TestLoadConsoleProviders(t *testing.T) {
	var auth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"m1"}]}`))
	}))
	defer server.Close()

	disabled := sealedRow(t, "off", server.URL+"/v1", testKey)
	disabled.Enabled = false
	unreadable := sealedRow(t, "moved", server.URL+"/v1", testKey)
	unreadable.Provider.Name = "moved-here"
	store := &memStore{rows: map[string]Stored{
		"on":         sealedRow(t, "on", server.URL+"/v1", testKey),
		"off":        disabled,
		"moved-here": unreadable,
	}}
	r := New(store, "", time.Second, discard).WithConsole(testBox(t), openGuard())
	conns, infos, err := r.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(conns) != 1 || len(infos) != 3 {
		t.Fatalf("connectors = %d, infos = %d", len(conns), len(infos))
	}
	byName := map[inferencegw.ProviderName]inferencegw.ProviderInfo{}
	for _, info := range infos {
		byName[info.Name] = info
		if info.Source != inferencegw.ProviderSourceAPI || info.Version != 1 || info.Preset != inferencegw.PresetCompatible {
			t.Errorf("info = %+v", info)
		}
	}
	if byName["compatible:off"].Enabled || byName["compatible:off"].BuildError != "" {
		t.Errorf("disabled = %+v", byName["compatible:off"])
	}
	if got := byName["compatible:moved-here"].BuildError; got != "The credential cannot be read. Enter it again." {
		t.Errorf("a key sealed for another row = %q", got)
	}
	if st := store.status("moved-here"); st.Phase != ip.PhaseInvalid || st.Conditions[0].Reason != reasonCredentialUnreadable {
		t.Errorf("status = %+v", st)
	}
	models, err := conns["compatible:on"].ListModels(t.Context())
	if err != nil || len(models) != 1 || auth != "Bearer "+testKey {
		t.Errorf("list = %v, %v", models, err)
	}
}

func TestConsoleProvidersAreCheckedOnTheSocket(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer server.Close()
	for _, apis := range [][]ip.API{
		{ip.APIChatCompletions}, {ip.APIMessages}, {ip.APISystemOne}, {ip.APIChatCompletions, ip.APIEmbeddings},
	} {
		row := sealedRow(t, "local", strings.Replace(server.URL, "127.0.0.1", "localhost", 1)+"/v1", testKey)
		row.Provider.Spec.Compatible.APIs = apis
		r := New(&memStore{rows: map[string]Stored{"local": row}}, "", time.Second, discard).
			WithConsole(testBox(t), &httpclient.EndpointGuard{AllowPrivate: true})
		conns, _, err := r.Load(t.Context())
		if err != nil || len(conns) != 1 {
			t.Fatalf("load = %v, %v", conns, err)
		}
		if _, err := conns["compatible:local"].ListModels(t.Context()); err == nil {
			t.Errorf("%v: a loopback address was listed", apis)
		}
	}
	if calls != 0 {
		t.Errorf("the server got %d refused calls", calls)
	}
}

func TestConsoleProvidersNeedTheKeyAndTheGuard(t *testing.T) {
	store := &memStore{rows: map[string]Stored{"a": sealedRow(t, "a", "https://a.test/v1", testKey)}}
	conns, infos, err := New(store, "", time.Second, discard).Load(t.Context())
	if err != nil || len(conns) != 0 || infos[0].BuildError == "" {
		t.Errorf("without WithConsole = %v, %+v, %v", conns, infos, err)
	}
}
