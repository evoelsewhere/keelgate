package declarative

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const registryYAML = `version: v1
tenants:
  - id: acme
    displayName: Acme
    state: active
    oidc: {issuerURL: https://idp, clientID: c, scopes: [openid]}
    apiAuthoring: Disabled
    budget: {limitUSD: 1000, resetCadence: monthly}
    events: {retentionDays: 90}
    ticketLimitUSD: 25
    stageLabelPrefix: "stage:"
  - id: beta
    state: active
    apiAuthoring: Enabled
    events: {retentionDays: 0}
  - id: gamma
    state: active
    apiAuthoring: Enabled
  - id: gone
    state: suspended
    events: {retentionDays: 7}
`

func writeRegistry(t *testing.T, path, body string, mod time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func TestRegistry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenants.yaml")
	writeRegistry(t, path, registryYAML, time.Unix(1, 0))
	r := NewRegistry(path)

	ids := r.TenantIDs()
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"acme", "beta", "gamma"}) {
		t.Errorf("TenantIDs() = %v, want the active tenants", ids)
	}
	for id, want := range map[string]bool{"acme": false, "beta": true, "gamma": true, "unknown": true} {
		if got := r.APIAuthoringEnabled(id); got != want {
			t.Errorf("APIAuthoringEnabled(%q) = %v, want %v", id, got, want)
		}
	}
	if b, ok := r.TenantBudget("acme"); !ok || b.LimitUSD != 1000 || b.ResetCadence != "monthly" {
		t.Errorf("TenantBudget(acme) = %+v, %v", b, ok)
	}
	if _, ok := r.TenantBudget("beta"); ok {
		t.Error("beta declares no budget")
	}
	if l, ok := r.TicketLimit("acme"); !ok || l != 25 {
		t.Errorf("TicketLimit(acme) = %v, %v", l, ok)
	}
	if _, ok := r.TicketLimit("beta"); ok {
		t.Error("beta declares no ticket limit")
	}
	if got := r.EventRetentionDays(); len(got) != 1 || got["acme"] != 90 {
		t.Errorf("EventRetentionDays() = %v, want only acme at 90", got)
	}
	if acme, beta := r.StageLabelPrefix("acme"), r.StageLabelPrefix("beta"); acme != "stage:" || beta != "" {
		t.Errorf("StageLabelPrefix = %q for acme and %q for beta, want stage: and none", acme, beta)
	}
	if err := r.Err(); err != nil {
		t.Errorf("Err() = %v", err)
	}
}

func TestRegistryReloadsAndKeepsLastGood(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenants.yaml")
	writeRegistry(t, path, registryYAML, time.Unix(1, 0))
	r := NewRegistry(path)
	if !r.APIAuthoringEnabled("beta") {
		t.Fatal("beta starts enabled")
	}

	writeRegistry(t, path, "tenants:\n  - {id: beta, state: active, apiAuthoring: Disabled}\n", time.Unix(2, 0))
	if r.APIAuthoringEnabled("beta") {
		t.Error("a changed file is re-read")
	}
	if slices.Contains(r.TenantIDs(), "acme") {
		t.Error("a tenant removed from the file is gone")
	}

	writeRegistry(t, path, "tenants: [", time.Unix(3, 0))
	if r.Err() == nil {
		t.Error("Err() reports a parse failure")
	}
	if r.APIAuthoringEnabled("beta") {
		t.Error("a parse failure keeps the last good file")
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if r.Err() == nil || r.APIAuthoringEnabled("beta") || !slices.Contains(r.TenantIDs(), "beta") {
		t.Error("a removed file keeps the last good contents and reports an error")
	}
}

func TestRegistryWithoutFile(t *testing.T) {
	for _, path := range []string{"", filepath.Join(t.TempDir(), "missing.yaml")} {
		r := NewRegistry(path)
		if len(r.TenantIDs()) != 0 {
			t.Errorf("%q: no tenants expected", path)
		}
		if !r.APIAuthoringEnabled("acme") || r.Err() != nil || r.Loaded() {
			t.Errorf("%q: defaults expected", path)
		}
	}
}

func TestRegistryWithNoTenantsIsLoaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenants.yaml")
	writeRegistry(t, path, "tenants: []\n", time.Unix(1, 0))
	r := NewRegistry(path)
	if !r.Loaded() {
		t.Fatal("a file with no tenants is loaded")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if !r.Loaded() || r.Err() == nil {
		t.Error("a good read of no tenants stays loaded after the file disappears")
	}
}

func TestRegistryUnreadableFromStartRefusesAPIWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenants.yaml")
	writeRegistry(t, path, "tenants: [", time.Unix(1, 0))
	r := NewRegistry(path)
	if r.APIAuthoringEnabled("acme") {
		t.Error("an unreadable registry with no good copy must refuse API writes")
	}
	if r.Err() == nil || r.Loaded() {
		t.Error("Err() reports the parse failure on every call, and nothing is loaded")
	}
	writeRegistry(t, path, registryYAML, time.Unix(2, 0))
	if !r.APIAuthoringEnabled("beta") || r.Err() != nil {
		t.Error("a fixed file is read again")
	}
}

// A read can fail once, as when a volume is slow to appear, and leave no trace on the file.
func TestRegistryReadsAgainAfterAFailedRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenants.yaml")
	writeRegistry(t, path, registryYAML, time.Unix(1, 0))
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("this user reads every file")
	}
	r := NewRegistry(path)
	if r.Active("beta") || r.Err() == nil {
		t.Fatal("the first read must fail for this test")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if !r.Active("beta") || r.Err() != nil {
		t.Errorf("beta active = %v, err = %v: the file reads again and has not changed", r.Active("beta"), r.Err())
	}
}

func TestTenantForNamespace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenants.yaml")
	writeRegistry(t, path, `version: v1
tenants:
  - {id: bare, state: active}
  - {id: acme, state: active, namespace: acme-prod}
  - {id: gone, state: suspended, namespace: gone-ns}
  - {id: dup1, state: active, namespace: shared-ns}
  - {id: dup2, state: active, namespace: shared-ns}
`, time.Unix(1, 0))
	r := NewRegistry(path)
	for ns, want := range map[string]string{"shared-ns": "", "acme-prod": "acme", "keelgate-tenant-acme": "", "gone-ns": "", "": ""} {
		got, ok := r.TenantForNamespace(ns)
		if got != want || ok != (want != "") {
			t.Errorf("TenantForNamespace(%q) = %q, %v; want %q", ns, got, ok, want)
		}
	}
	if _, ok := NewRegistry("").TenantForNamespace("acme-prod"); ok {
		t.Error("an unset registry mapped a namespace")
	}
}

func TestRegistryActive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenants.yaml")
	if !NewRegistry("").Active("acme") {
		t.Error("without a registry configured every tenant is active")
	}
	r := NewRegistry(path)
	if r.Active("acme") {
		t.Error("a registry that was never written has no tenant")
	}
	if err := os.WriteFile(path, []byte("tenants: [{id: acme, state: active}, {id: idle, state: suspended}]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !r.Active("acme") || r.Active("idle") || r.Active("other") {
		t.Error("only the active tenants of the file are active")
	}
}

func TestRegistry_ManagesPlatform(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenants.yaml")
	data, err := MarshalRegistry([]RegistryEntry{{ID: "a", State: "active"}, {ID: "b", State: "active", ManagesPlatform: true}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(path)
	if r.ManagesPlatform("a") || !r.ManagesPlatform("b") {
		t.Errorf("ManagesPlatform(a, b) = %v, %v, want false, true", r.ManagesPlatform("a"), r.ManagesPlatform("b"))
	}
}
