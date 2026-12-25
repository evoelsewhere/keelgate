package apply_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/apply"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

var errAway = errors.New("connection refused")

// awayClient fails every call while away is set, as a service that restarts.
type awayClient struct {
	*fake
	away bool
}

func (c *awayClient) List(ctx context.Context, kind, tenant string) ([]declarative.Declared, error) {
	if c.away {
		return nil, errAway
	}
	return c.fake.List(ctx, kind, tenant)
}

func (c *awayClient) Apply(ctx context.Context, kind string, item declarative.Item) (declarative.Result, error) {
	if c.away {
		return declarative.Result{}, errAway
	}
	return c.fake.Apply(ctx, kind, item)
}

// withTriggers is a pruning reconciler whose triggers service is c.
func (e *env) withTriggers(c apply.Client) *apply.Reconciler {
	return apply.New(apply.Options{
		Clients: apply.Clients{Agents: e.agents, Triggers: c, Policy: e.policy, Inference: e.inference, Skills: e.skills},
		OutDir:  e.out, Prune: true, AllowEmpty: true,
	})
}

// networkStays reports whether the example tenant still has its Docker network.
func (e *env) networkStays() bool {
	_, ok := e.agents.items[declarative.KindTenants+"/example"]["example"]
	return ok
}

func (e *env) removedTenants(t *testing.T) []string {
	t.Helper()
	var ids []string
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(e.out, apply.RemovedTenantsFile))), &ids); err != nil {
		t.Fatalf("removed tenants: %v", err)
	}
	return ids
}

func run(t *testing.T, rec *apply.Reconciler, dir string) *apply.Report {
	t.Helper()
	rep, err := rec.Run(t.Context(), load(t, dir))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return rep
}

func TestRemovedTenant_IsCleanedUpAfterAServiceWasAway(t *testing.T) {
	e := newEnv(t)
	triggers := &awayClient{fake: e.triggers}
	rec := e.withTriggers(triggers)
	run(t, rec, exampleDir)
	empty := t.TempDir()

	triggers.away = true
	if rep := run(t, rec, empty); rep.OK() {
		t.Fatal("the run does not report the failure")
	}
	if !e.networkStays() {
		t.Error("the network went although the items of one service could not be listed")
	}

	triggers.away = false
	if rep := run(t, rec, empty); !rep.OK() {
		t.Fatalf("the run with the service back: %s", rep.Summary())
	}
	if left := e.triggers.items["triggers/example"]; len(left) != 0 || e.networkStays() {
		t.Errorf("triggers left = %d, network stays = %v", len(left), e.networkStays())
	}
	if ids := e.removedTenants(t); len(ids) != 0 {
		t.Errorf("tenants still to clean up = %v", ids)
	}
}

func TestRemovedTenant_ADeferredDeleteIsRepeated(t *testing.T) {
	e := newEnv(t)
	rec := e.reconciler(true)
	run(t, rec, exampleDir)
	e.agents.refuse["agents/reviewer"] = true
	empty := t.TempDir()

	if rep := run(t, rec, empty); rep.PruneDeferred == 0 {
		t.Fatal("no deferred delete")
	}
	if !e.networkStays() {
		t.Error("the network went before the last item")
	}
	if ids := e.removedTenants(t); !slices.Equal(ids, []string{"example"}) {
		t.Errorf("tenants still to clean up = %v", ids)
	}

	delete(e.agents.refuse, "agents/reviewer")
	run(t, rec, empty)
	if hasItem(e.agents, "agents/example", "reviewer") || e.networkStays() {
		t.Error("the agent or the network of the removed tenant stays")
	}
}

func TestRemovedTenant_IsCleanedUpByALaterRunThatPrunes(t *testing.T) {
	e := newEnv(t)
	run(t, e.reconciler(true), exampleDir)
	empty := t.TempDir()
	run(t, e.reconciler(false), empty)

	run(t, e.reconciler(true), empty)

	if hasItem(e.agents, "agents/example", "reviewer") || e.networkStays() {
		t.Error("the items of the tenant removed while prune was off stay")
	}
}

func TestRemovedTenant_ThatComesBackKeepsItsItems(t *testing.T) {
	e := newEnv(t)
	triggers := &awayClient{fake: e.triggers}
	rec := e.withTriggers(triggers)
	run(t, rec, exampleDir)
	triggers.away = true
	run(t, rec, t.TempDir())
	triggers.away = false
	deleted := len(e.triggers.deleted)

	if rep := run(t, rec, exampleDir); !rep.OK() {
		t.Fatalf("%s", rep.Summary())
	}

	if len(e.triggers.deleted) != deleted || !e.networkStays() {
		t.Errorf("deleted = %v after the tenant came back", e.triggers.deleted)
	}
	if ids := e.removedTenants(t); len(ids) != 0 {
		t.Errorf("tenants still to clean up = %v", ids)
	}
}

// A suspended tenant leaves the registry too, so its clean-up must be remembered from there on.
func TestRemovedTenant_IsCleanedUpWhenItWasSuspendedBefore(t *testing.T) {
	e := newEnv(t)
	triggers := &awayClient{fake: e.triggers}
	rec := e.withTriggers(triggers)
	run(t, rec, exampleDir)
	suspended := t.TempDir()
	copyDir(t, exampleDir, suspended)
	file := filepath.Join(suspended, "tenant.yaml")
	if err := os.WriteFile(file, []byte(strings.Replace(readFile(t, file), "spec:\n", "spec:\n  active: false\n", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	triggers.away = true
	run(t, rec, suspended)
	triggers.away = false

	run(t, rec, t.TempDir())

	if left := e.triggers.items["triggers/example"]; len(left) != 0 || e.networkStays() {
		t.Errorf("triggers left = %d, network stays = %v", len(left), e.networkStays())
	}
}

// confidential is a tenant with a client secret, signed in at issuer as client.
func confidential(t *testing.T, issuer, client, more string) string {
	t.Helper()
	dir := t.TempDir()
	doc := `apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: KeelgateTenant
metadata: {name: acme}
spec:
  displayName: Acme
  oidc:
    issuerURL: ` + issuer + `
    clientID: ` + client + `
    emailDomains: [acme.example]
    clientSecretRef: {name: acme-oidc}
` + more
	if err := os.WriteFile(filepath.Join(dir, "tenant.yaml"), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

const (
	issuer = "https://idp.example.com"
	client = "keelgate"
)

// applySecrets runs dir with the client secret file holding stored, under key.
func applySecrets(t *testing.T, e *env, dir, key, stored string) *apply.Report {
	t.Helper()
	root := t.TempDir()
	secret := filepath.Join(root, v1.SystemNamespace, "acme-oidc")
	if err := os.MkdirAll(secret, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(secret, key), []byte(stored), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := manifest.LoadDir(dir, manifest.DirSecrets{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := e.reconciler(true).Run(t.Context(), set)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func (e *env) clientSecrets(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(readFile(t, filepath.Join(e.out, apply.ClientSecretsDir, apply.ClientSecretsFile)))
}

func TestClientSecret_HasNoTrailingLineBreak(t *testing.T) {
	for _, stored := range []string{"s3cret\n", "s3cret\r\n", "s3cret"} {
		e := newEnv(t)
		applySecrets(t, e, confidential(t, issuer, client, ""), apply.OIDCSecretKey, stored)
		if got := e.clientSecrets(t); got != "acme: s3cret" {
			t.Errorf("secret file %q: client secrets = %q", stored, got)
		}
	}
}

func TestClientSecret_AMissingSecretKeepsTheLastOneForTheSameProvider(t *testing.T) {
	cases := map[string]struct {
		issuer, client string
		run            func(t *testing.T, e *env, dir string) *apply.Report
		kept           bool
	}{
		"no secrets directory": {issuer, client, func(t *testing.T, e *env, dir string) *apply.Report {
			return run(t, e.reconciler(true), dir)
		}, true},
		"no key in the secret": {issuer, client, func(t *testing.T, e *env, dir string) *apply.Report {
			return applySecrets(t, e, dir, "OTHER", "x")
		}, true},
		"another issuer": {"https://other.example.com", client, func(t *testing.T, e *env, dir string) *apply.Report {
			return run(t, e.reconciler(true), dir)
		}, false},
		"another client id": {issuer, "other", func(t *testing.T, e *env, dir string) *apply.Report {
			return run(t, e.reconciler(true), dir)
		}, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			if rep := applySecrets(t, e, confidential(t, issuer, client, ""), apply.OIDCSecretKey, "s3cret"); !rep.OK() {
				t.Fatalf("first apply: %s", rep.Summary())
			}

			rep := c.run(t, e, confidential(t, c.issuer, c.client, ""))

			if rep.OK() || !strings.Contains(rep.Summary(), `tenant "acme"`) || !strings.Contains(rep.Summary(), "acme-oidc") {
				t.Errorf("the run does not name the tenant and the Secret:\n%s", rep.Summary())
			}
			if got := strings.Contains(e.clientSecrets(t), "s3cret"); got != c.kept {
				t.Errorf("client secrets = %q, kept = %v, want %v", e.clientSecrets(t), got, c.kept)
			}
		})
	}
}

// webhookPaths reads the webhook address of each integration of the registry.
func (e *env) webhookPaths(t *testing.T) []string {
	t.Helper()
	var entries []struct {
		WebhookPath string `json:"webhook_path"`
	}
	raw := readFile(t, filepath.Join(e.out, apply.IntegrationsDir, apply.IntegrationsFile))
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		t.Fatalf("integration registry: %v", err)
	}
	var paths []string
	for _, entry := range entries {
		paths = append(paths, entry.WebhookPath)
	}
	return paths
}

func TestIntegration_KeepsItsWebhookAddressWhileTheTriggersServiceIsAway(t *testing.T) {
	e := newEnv(t)
	triggers := &awayClient{fake: e.triggers}
	rec := e.withTriggers(triggers)
	run(t, rec, exampleDir)
	before := e.webhookPaths(t)
	if len(before) == 0 || !strings.HasPrefix(before[0], "/api/v1/webhooks/id-") {
		t.Fatalf("webhook paths = %q", before)
	}

	triggers.away = true
	for range 2 {
		if rep := run(t, rec, exampleDir); rep.OK() {
			t.Fatal("the run does not report the failure")
		}
		if got := e.webhookPaths(t); !slices.Equal(got, before) {
			t.Errorf("webhook paths = %q, want %q", got, before)
		}
	}
}

// An integration that projects no source any more has no address.
func TestIntegration_WithoutASourceHasNoWebhookAddress(t *testing.T) {
	e := newEnv(t)
	rec := e.reconciler(true)
	run(t, rec, exampleDir)
	dir := t.TempDir()
	copyDir(t, exampleDir, dir)
	file := filepath.Join(dir, "integration.yaml")
	broken := strings.Replace(readFile(t, file), "provider: github\n", "provider: github\n  endpoints: {api: \"http://localhost\"}\n", 1)
	if err := os.WriteFile(file, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}

	run(t, rec, dir)

	if got := e.webhookPaths(t); got[0] != "" {
		t.Errorf("webhook path = %q, want none", got[0])
	}
}

func TestLoadDir_ARoleNamesADeclaredTenant(t *testing.T) {
	role := func(tenant string) string {
		return `---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: PolicyRole
metadata: {name: ops, namespace: keelgate-system}
spec:
  tenant: ` + tenant + `
  scopes: ["inference:invoke"]
`
	}

	_, err := manifest.LoadDir(confidential(t, issuer, client, role("acmee")), nil)
	if !errors.Is(err, manifest.ErrNamespace) {
		t.Fatalf("a role for an undeclared tenant = %v, want ErrNamespace", err)
	}
	for _, word := range []string{"tenant.yaml", "ops", "acmee"} {
		if !strings.Contains(err.Error(), word) {
			t.Errorf("the error %q does not name %q", err, word)
		}
	}

	suspended := confidential(t, issuer, client, "  active: false\n"+role("acme"))
	if _, err := manifest.LoadDir(suspended, nil); err != nil {
		t.Errorf("a role for a suspended tenant: %v", err)
	}
}

func TestRun_ReportsAFailedRemovalOfAccountLinks(t *testing.T) {
	e := newEnv(t)
	var swept []string
	rec := apply.New(apply.Options{
		Clients: apply.Clients{Agents: e.agents, Triggers: e.triggers, Policy: e.policy, Inference: e.inference, Skills: e.skills},
		OutDir:  e.out, Prune: true, AllowEmpty: true,
		SweepLinks: func(_ context.Context, tenant string, _ []apply.IntegrationRef) error {
			swept = append(swept, tenant)
			return errAway
		},
	})

	rep := run(t, rec, exampleDir)

	if rep.OK() || !strings.Contains(rep.Summary(), `tenant "example"`) || len(swept) != 1 {
		t.Errorf("swept %v, and the run says: %s", swept, rep.Summary())
	}
}
