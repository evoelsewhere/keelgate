package manifest_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

const exampleDir = "../testdata/example"

func TestLoadDirExample(t *testing.T) {
	set, err := manifest.LoadDir(exampleDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	agent := set.Get(manifest.Key{Kind: v1.KindAgent, Namespace: "keelgate-tenant-example", Name: "reviewer"})
	if agent == nil {
		t.Fatal("the Agent is not in the set, or not in the tenant's default namespace")
	}
	if agent.Tenant != "example" {
		t.Errorf("tenant = %q, want example", agent.Tenant)
	}
	spec := agent.Typed.(*v1.Agent).Spec
	if spec.Framework != "claude-code" || spec.IdentityMode != "autonomous" {
		t.Errorf("defaults not applied: framework %q, identityMode %q", spec.Framework, spec.IdentityMode)
	}
	if spec.Budget.ResetCadence != "monthly" {
		t.Errorf("budget cadence = %q, want the monthly default", spec.Budget.ResetCadence)
	}

	vm := set.Get(manifest.Key{Kind: v1.KindVirtualModel, Namespace: v1.SystemNamespace, Name: "example-sonnet"})
	if vm == nil || vm.Tenant != declarative.PlatformTenant {
		t.Fatalf("VirtualModel = %+v, want one in the system namespace for the platform tenant", vm)
	}
	if !vm.Typed.(*v1.VirtualModel).Spec.Enabled || !vm.Typed.(*v1.VirtualModel).Spec.Routes[0].Enabled {
		t.Error("enabled does not default to true")
	}

	role := set.Get(manifest.Key{Kind: v1.KindPolicyRole, Namespace: v1.SystemNamespace, Name: "example-platform-admins"})
	if role == nil || role.Tenant != "example" {
		t.Fatalf("a system PolicyRole must belong to the tenant its spec names, got %+v", role)
	}

	trig := set.Get(manifest.Key{Kind: v1.KindTrigger, Namespace: "keelgate-tenant-example", Name: "weekly"})
	if trig.Typed.(*v1.Trigger).Spec.Enabled {
		t.Error("enabled: false was overwritten by the default")
	}
	if tz := trig.Typed.(*v1.Trigger).Spec.Schedule.Timezone; tz != "UTC" {
		t.Errorf("timezone = %q, want the UTC default", tz)
	}
}

func TestIdentityIsStable(t *testing.T) {
	a, _ := manifest.LoadDir(exampleDir, nil)
	b, _ := manifest.LoadDir(exampleDir, nil)
	k := manifest.Key{Kind: v1.KindAgent, Namespace: "keelgate-tenant-example", Name: "reviewer"}
	if a.Get(k).UID() != b.Get(k).UID() || a.Get(k).Generation() != b.Get(k).Generation() {
		t.Error("uid and generation must not change between loads")
	}
	if a.Get(k).UID() == a.Get(manifest.Key{Kind: v1.KindEnvironment, Namespace: "keelgate-tenant-example", Name: "base"}).UID() {
		t.Error("two resources share a uid")
	}
	changed, _ := manifest.LoadBytes("x.yaml", []byte(strings.Replace(mustRead(t, "agents.yaml"), "displayName: Reviewer", "displayName: Reviewer 2", 1)))
	_ = changed
}

func mustRead(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(exampleDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const tenantDoc = `apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: KeelgateTenant
metadata: {name: acme}
spec:
  displayName: Acme
  oidc: {issuerURL: "https://idp.test", clientID: acme}
---
`

func TestLoadRejects(t *testing.T) {
	agent := func(body string) string {
		return tenantDoc + "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: Agent\nmetadata: {name: " + body
	}
	for _, tc := range []struct {
		name string
		doc  string
		want string
		is   error
	}{
		{"unknown field", agent("a}\nspec: {displayName: A, model: {family: f, name: m1}, modle: x}"), "unknown field", nil},
		{"unknown kind", "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: Widget\nmetadata: {name: w}\nspec: {}", "Widget", manifest.ErrUnknownKind},
		{"wrong group", "apiVersion: example.test/v1\nkind: Agent\nmetadata: {name: w}\nspec: {}", "example.test/v1", manifest.ErrUnknownKind},
		{"reserved agent name", agent("delegated}\nspec: {displayName: A, model: {family: f, name: m1}}"), "must not be delegated", v1.ErrInvalid},
		{"agent name starts with digit", agent("1-a}\nspec: {displayName: A, model: {family: f, name: m1}}"), "DNS-1035", v1.ErrInvalid},
		{"bad framework", agent("a}\nspec: {displayName: A, framework: emacs, model: {family: f, name: m1}}"), "spec.framework", v1.ErrInvalid},
		{"duplicate", agent("a}\nspec: {displayName: A, model: {family: f, name: m1}}\n---\n" + agent("a}\nspec: {displayName: A, model: {family: f, name: m1}}")), "declared twice", manifest.ErrDuplicate},
		{"namespace of no tenant", tenantDoc + "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: Environment\nmetadata: {name: e, namespace: other}\nspec: {displayName: E}", "belongs to no tenant", manifest.ErrNamespace},
		{"not yaml", "kind: [", "", manifest.ErrSyntax},
		{"system namespace tenant", "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: KeelgateTenant\nmetadata: {name: acme}\nspec: {displayName: A, namespace: keelgate-system, oidc: {issuerURL: u, clientID: cid}}", "system namespace", v1.ErrInvalid},
		{"tenant forwarding mcp", tenantDoc + "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: MCPServer\nmetadata: {name: m}\nspec: {endpoint: \"https://m.test\", callerIdentity: forward}", "callerIdentity: forward", manifest.ErrNamespace},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := manifest.LoadBytes("test.yaml", []byte(tc.doc))
			if err == nil {
				t.Fatal("loaded without an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want it to contain %q", err, tc.want)
			}
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Errorf("error = %v, want it to wrap %v", err, tc.is)
			}
		})
	}
}

func TestTwoTenantsNeedANamespace(t *testing.T) {
	two := tenantDoc + strings.Replace(tenantDoc, "acme", "beta", 2) +
		"apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: Environment\nmetadata: {name: e}\nspec: {displayName: E}"
	if _, err := manifest.LoadBytes("two.yaml", []byte(two)); !errors.Is(err, manifest.ErrNamespace) {
		t.Fatalf("err = %v, want a namespace error: the directory declares two tenants", err)
	}
	ok := strings.Replace(two, "metadata: {name: e}", "metadata: {name: e, namespace: keelgate-tenant-beta}", 1)
	set, err := manifest.LoadBytes("two.yaml", []byte(ok))
	if err != nil {
		t.Fatal(err)
	}
	if got := set.OfKind(v1.KindEnvironment)[0].Tenant; got != "beta" {
		t.Errorf("tenant = %q, want beta", got)
	}
}

func TestSharedNamespaceAndEmailDomain(t *testing.T) {
	tenant := func(name, ns, domain string) string {
		return "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: KeelgateTenant\nmetadata: {name: " + name + "}\nspec:\n  displayName: " + name + "\n  namespace: " + ns +
			"\n  oidc: {issuerURL: \"https://idp.test\", clientID: c, emailDomains: [" + domain + "]}\n---\n"
	}
	if _, err := manifest.LoadBytes("t.yaml", []byte(tenant("a", "shared", "a.test")+tenant("b", "shared", "b.test"))); !errors.Is(err, manifest.ErrNamespace) {
		t.Errorf("two tenants in one namespace: err = %v", err)
	}
	_, err := manifest.LoadBytes("t.yaml", []byte(tenant("a", "ns-a", "same.test")+tenant("b", "ns-b", "same.test")))
	if err == nil || !strings.Contains(err.Error(), `email domain "same.test" belongs to tenant "a"`) {
		t.Errorf("a contested email domain: err = %v, want the tenant sorting last refused", err)
	}
}

func TestDuplicateRolesAndModels(t *testing.T) {
	role := func(name, role string) string {
		return "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: PolicyRole\nmetadata: {name: " + name + "}\nspec: {role: " + role + ", scopes: [\"a:b\"]}\n---\n"
	}
	if _, err := manifest.LoadBytes("r.yaml", []byte(tenantDoc+role("one", "admins")+role("two", "admins"))); !errors.Is(err, manifest.ErrDuplicate) {
		t.Errorf("two roles for one claim: err = %v", err)
	}
	if _, err := manifest.LoadBytes("r.yaml", []byte(tenantDoc+role("one", "admins")+role("two", "ops"))); err != nil {
		t.Errorf("different claims: %v", err)
	}
}

func TestSecrets(t *testing.T) {
	set, err := manifest.LoadBytes("s.yaml", []byte(`apiVersion: v1
kind: Secret
metadata: {name: plain, namespace: keelgate-system}
stringData: {a: one}
data: {b: dHdv}
---
apiVersion: v1
kind: Secret
metadata: {name: bad, namespace: keelgate-system}
data: {b: "!!!"}
`))
	if err == nil || !strings.Contains(err.Error(), "not base64") {
		t.Fatalf("err = %v, want a base64 error", err)
	}
	data, labeled, ok := set.SecretData("keelgate-system", "plain")
	if !ok || labeled || string(data["a"]) != "one" || string(data["b"]) != "two" {
		t.Errorf("SecretData = %v, %v, %v", data, labeled, ok)
	}
}

func TestDirSecrets(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "ns", "cred"), 0o755))
	must(os.WriteFile(filepath.Join(root, "ns", "cred", "token"), []byte("t"), 0o600))
	must(os.MkdirAll(filepath.Join(root, "any"), 0o755))
	must(os.WriteFile(filepath.Join(root, "any", "k"), []byte("k"), 0o600))
	must(os.WriteFile(filepath.Join(root, "ns", "cred", ".dockerconfigjson"), []byte("{}"), 0o600))
	must(os.WriteFile(filepath.Join(root, "ns", "cred", ".DS_Store"), []byte("x"), 0o600))
	store := manifest.DirSecrets{Root: root}
	if d, ok := store.Secret("ns", "cred"); !ok || string(d["token"]) != "t" {
		t.Errorf("namespaced secret = %v, %v", d, ok)
	} else if string(d[manifest.DockerConfigKey]) != "{}" || len(d) != 2 {
		t.Errorf("keys = %v, want token and the registry credentials, and no other hidden file", d)
	}
	if d, ok := store.Secret("other", "any"); !ok || string(d["k"]) != "k" {
		t.Errorf("namespace-less secret = %v, %v", d, ok)
	}
	if _, ok := store.Secret("ns", "../ns"); ok {
		t.Error("a name must not leave the directory")
	}
}

func TestLoadDirSkipsDotDirectories(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "x.yaml"), []byte("kind: ["), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := manifest.LoadDir(dir, nil); err != nil {
		t.Fatalf("LoadDir = %v, want an empty set", err)
	}
}

// Only one tenant may manage the platform, and the refusal names both.
func TestLoadRefusesTwoManagingTenants(t *testing.T) {
	tenant := func(name, manages string) string {
		return "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: KeelgateTenant\nmetadata: {name: " + name + "}\n" +
			"spec: {displayName: " + name + ", oidc: {issuerURL: \"https://i.test\", clientID: c}, managesPlatform: " + manages + "}\n"
	}
	load := func(second string) error {
		dir := t.TempDir()
		for file, content := range map[string]string{"one.yaml": tenant("one", "true"), "two.yaml": tenant("two", second)} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		_, err := manifest.LoadDir(dir, nil)
		return err
	}
	if err := load("false"); err != nil {
		t.Fatalf("one managing tenant: %v", err)
	}
	err := load("true")
	if err == nil {
		t.Fatal("two managing tenants were accepted")
	}
	for _, want := range []string{`"one"`, "one.yaml", `"two"`, "two.yaml", "spec.managesPlatform"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %s", err, want)
		}
	}
}

// A marker may carry a comment or content, and a document may end with "...". No document is dropped.
func TestEveryDocumentIsRead(t *testing.T) {
	env := func(name string) string {
		return "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: Environment\nmetadata: {name: " + name + "}\nspec:\n  displayName: X\n  setupScript: |\n    --- not a marker\n    echo hi\n"
	}
	for name, doc := range map[string]string{
		"bare":         env("a") + "---\n" + env("b"),
		"spaces":       env("a") + "---  \n" + env("b"),
		"comment":      "--- # first\n" + env("a") + "--- # second\n" + env("b"),
		"tab":          env("a") + "---\t# second\n" + env("b"),
		"end":          env("a") + "...\n" + env("b"),
		"end and next": env("a") + "... # done\n---\n" + env("b"),
		"content":      env("a") + "--- {apiVersion: keelgate.evoelsewhere.asia/v1alpha1, kind: Environment, metadata: {name: b}, spec: {displayName: X}}\n",
		"windows":      strings.ReplaceAll(env("a")+"--- # second\n"+env("b"), "\n", "\r\n"),
	} {
		t.Run(name, func(t *testing.T) {
			set, err := manifest.LoadRepository(map[string][]byte{"x.yaml": []byte(doc)}, "acme", "Environment")
			if err != nil || len(set.Resources) != 2 {
				t.Errorf("read %d documents, %v; want 2", len(set.Resources), err)
			}
		})
	}
}
