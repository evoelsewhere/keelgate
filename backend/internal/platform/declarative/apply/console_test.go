package apply_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/apply"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

const (
	consoleID    = "0b6f2c1e-6a6f-4c38-9d0b-2f7a3c9e51d4"
	consoleName  = "github-acme"
	consoleKey   = "marker-console-private-key"
	consoleHook  = "marker-console-webhook-secret"
	consoleOAuth = "marker-console-client-secret"
)

var consoleMarkers = []string{consoleKey, consoleHook, consoleOAuth}

var (
	connectionsPath  = filepath.Join(apply.ConnectionsDir, apply.ConnectionsFile)
	serversPath      = filepath.Join(apply.MCPServersDir, apply.MCPServersFile)
	integrationsPath = filepath.Join(apply.IntegrationsDir, apply.IntegrationsFile)
)

func testBox(t *testing.T) *secretbox.Box {
	t.Helper()
	box, err := secretbox.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return box
}

// consoleResource is a GitHub integration as keelgate-agents hands it over.
func consoleResource(t *testing.T, box *secretbox.Box, id, name, owner string) declarative.ConsoleResource {
	t.Helper()
	ref := func(key string) v1.SecretKeyRef { return v1.SecretKeyRef{Name: manifest.ConsoleSecretName, Key: key} }
	spec, err := json.Marshal(v1.IntegrationSpec{
		Provider: "github", DisplayName: owner,
		GitHub: &v1.IntegrationGitHub{AppID: "7", InstallationID: 9, Owner: owner,
			PrivateKeyRef: ref("private-key"), WebhookSecretRef: ref("webhook-secret"),
			Permissions: map[string]string{"contents": "write"}},
		AccountLinking: &v1.IntegrationAccountLinking{ClientID: "Iv1.console", ClientSecretRef: ref("client-secret")},
	})
	if err != nil {
		t.Fatal(err)
	}
	res := declarative.ConsoleResource{ID: id, TenantID: "example", Kind: v1.KindIntegration, Name: name, Version: 1, Spec: spec,
		SealedCredentials: map[string]string{}}
	for field, value := range map[string]string{"private-key": consoleKey, "webhook-secret": consoleHook, "client-secret": consoleOAuth} {
		sealed, err := box.Seal(secretbox.ConsoleCredentialPlace(res.Kind, res.TenantID, res.Name, field), []byte(value))
		if err != nil {
			t.Fatal(err)
		}
		res.SealedCredentials[field] = sealed
	}
	return res
}

// originTriggers is the triggers service: it takes the id a console item names and never lets one origin replace the
// other's source.
type originTriggers struct{ *fake }

func (o originTriggers) Apply(ctx context.Context, kind string, item declarative.Item) (declarative.Result, error) {
	o.mu.Lock()
	held, ok := o.items[kind+"/"+item.TenantID][item.Name]
	o.mu.Unlock()
	if ok && declarative.IsConsoleUID(held.UID) != declarative.IsConsoleUID(item.UID) {
		return declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: "taken"}, nil
	}
	res, err := o.fake.Apply(ctx, kind, item)
	if item.ID != "" {
		res.ID = item.ID
	}
	return res, err
}

// sweep records one call of the account link sweep.
type sweep struct {
	origin, tenant string
	keep           []apply.IntegrationRef
}

type both struct {
	*env
	box *secretbox.Box
	log bytes.Buffer

	mu     sync.Mutex
	sweeps []sweep
}

func newBoth(t *testing.T) *both {
	t.Helper()
	return &both{env: newEnv(t), box: testBox(t)}
}

func (b *both) options(origin string) apply.Options {
	opts := apply.Options{
		Clients: apply.Clients{Agents: b.agents, Triggers: originTriggers{b.triggers}, Policy: b.policy, Inference: b.inference, Skills: b.skills},
		OutDir:  b.out, Prune: true, AllowEmpty: true, Origin: origin,
		SweepLinks: func(_ context.Context, tenant string, keep []apply.IntegrationRef) error {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.sweeps = append(b.sweeps, sweep{origin, tenant, keep})
			return nil
		},
	}
	if origin == declarative.OriginConsole {
		opts.Box = b.box
	}
	return opts
}

// apply runs `keelgate apply` on dir.
func (b *both) apply(t *testing.T, dir string) *apply.Report {
	t.Helper()
	return run(t, apply.New(b.options("")), dir)
}

// sync runs config-sync on the resources.
func (b *both) sync(t *testing.T, resources ...declarative.ConsoleResource) *apply.Report {
	t.Helper()
	rep, err := apply.New(b.options(declarative.OriginConsole)).Sync(t.Context(), resources)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	b.log.WriteString(rep.Summary())
	return rep
}

// entries reads a registry file by entry name.
func (b *both) entries(t *testing.T, rel string) map[string]map[string]any {
	t.Helper()
	var list []map[string]any
	readJSON(t, filepath.Join(b.out, rel), &list)
	out := map[string]map[string]any{}
	for _, e := range list {
		name := e["name"].(string)
		if out[name] != nil {
			t.Errorf("%s holds %q twice", rel, name)
		}
		out[name] = e
	}
	return out
}

func (b *both) registries(t *testing.T) string {
	t.Helper()
	return readFile(t, filepath.Join(b.out, connectionsPath)) + readFile(t, filepath.Join(b.out, serversPath)) +
		readFile(t, filepath.Join(b.out, integrationsPath))
}

// sealedFiles opens every sealed file of the two directories of secrets.
func (b *both) sealedFiles(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range []string{apply.ConnectionSecretsDir, apply.IntegrationSecretsDir} {
		files, err := os.ReadDir(filepath.Join(b.out, dir))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			data := readFile(t, filepath.Join(b.out, dir, f.Name()))
			if !secretbox.Sealed([]byte(data)) {
				continue
			}
			plain, err := b.box.Open(secretbox.RegistryFilePlace(dir, f.Name()), data)
			if err != nil {
				t.Fatalf("open %s/%s: %v", dir, f.Name(), err)
			}
			out[dir+"/"+f.Name()] = string(plain)
		}
	}
	return out
}

// noCredentialInClear fails when a console credential is readable in a file of the registry or in a report.
func (b *both) noCredentialInClear(t *testing.T) {
	t.Helper()
	texts := map[string]string{"reports": b.log.String()}
	err := filepath.WalkDir(b.out, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() != apply.LockFile {
			texts[path] = readFile(t, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for where, text := range texts {
		for _, marker := range consoleMarkers {
			if strings.Contains(text, marker) {
				t.Errorf("%s holds %s in clear text", where, marker)
			}
		}
	}
}

// declaredStays fails when an item of the example directory is gone.
func (b *both) declaredStays(t *testing.T) {
	t.Helper()
	for rel, name := range map[string]string{connectionsPath: "stripe", serversPath: "docs", integrationsPath: "github-example-org"} {
		e := b.entries(t, rel)[name]
		if e == nil || e["origin"] != nil {
			t.Errorf("%s: declared %q = %v", rel, name, e)
		}
	}
	if got := readFile(t, filepath.Join(b.out, apply.ConnectionSecretsDir, "example.stripe.key")); got != "sk_test_example" {
		t.Errorf("declared connection secret = %q", got)
	}
	if !hasItem(b.triggers, "triggersources/example", "github-example-org") {
		t.Error("the declared source is gone")
	}
}

func (b *both) consoleStays(t *testing.T) {
	t.Helper()
	ig := b.entries(t, integrationsPath)[consoleName]
	if ig == nil || ig["origin"] != "console" || ig["uid"] != "console:"+consoleID ||
		ig["webhook_path"] != "/api/v1/webhooks/"+consoleID || ig["fault"] != nil || ig["connection"] != consoleName {
		t.Errorf("console integration = %v", ig)
	}
	if c := b.entries(t, connectionsPath)[consoleName]; c == nil || c["origin"] != "console" || c["adapter"] != "github_app" {
		t.Errorf("console connection = %v", c)
	}
	if s := b.entries(t, serversPath)[consoleName]; s == nil || s["origin"] != "console" || s["auth_connection"] != consoleName {
		t.Errorf("console MCP server = %v", s)
	}
	want := map[string]string{
		"connection-secrets/example.github-acme.key":                            consoleKey,
		"integration-secrets/keelgate-tenant-example.github-acme.client-secret": consoleOAuth,
	}
	got := b.sealedFiles(t)
	for name, value := range want {
		if got[name] != value {
			t.Errorf("sealed file %s = %q", name, got[name])
		}
	}
	it := b.triggers.item(declarative.KindTriggerSources, "example", consoleName)
	if it.ID != consoleID || it.UID != "console:"+consoleID || string(it.Secret) != consoleHook {
		t.Errorf("console source = id %q uid %q", it.ID, it.UID)
	}
}

func (b *both) consoleGone(t *testing.T) {
	t.Helper()
	b.consoleWithdrawn(t)
	if hasItem(b.triggers, "triggersources/example", consoleName) {
		t.Error("the console source stays")
	}
}

// consoleWithdrawn fails when the registry still holds the console item. Its source may stay.
func (b *both) consoleWithdrawn(t *testing.T) {
	t.Helper()
	for _, rel := range []string{connectionsPath, serversPath, integrationsPath} {
		if e := b.entries(t, rel)[consoleName]; e != nil {
			t.Errorf("%s still holds the console item: %v", rel, e)
		}
	}
	if got := b.sealedFiles(t); len(got) != 0 {
		t.Errorf("sealed files stay: %v", got)
	}
}

func TestTwoWriters_ApplyThenSync(t *testing.T) {
	b := newBoth(t)
	res := consoleResource(t, b.box, consoleID, consoleName, "acme")
	b.apply(t, exampleDir)
	declared := readFile(t, filepath.Join(b.out, integrationsPath))

	if rep := b.sync(t, res); !rep.OK() {
		t.Fatalf("%s", rep.Summary())
	}

	b.declaredStays(t)
	b.consoleStays(t)
	b.noCredentialInClear(t)
	// The other writer's entry is copied, not rendered again.
	entry := strings.TrimSuffix(strings.TrimPrefix(declared, "["), "]")
	if got := readFile(t, filepath.Join(b.out, integrationsPath)); !strings.Contains(got, entry) {
		t.Errorf("the declared entry changed:\n%s\n%s", declared, got)
	}
	// Neither writer rewrites a file when nothing changed, a sealed one included.
	if rep := b.sync(t, res); len(rep.Written) != 0 {
		t.Errorf("a second sync wrote %v", rep.Written)
	}
	if rep := b.apply(t, exampleDir); len(rep.Written) != 0 {
		t.Errorf("a second apply wrote %v", rep.Written)
	}
	b.consoleStays(t)
	if rep := b.sync(t, res); len(rep.Written) != 0 {
		t.Errorf("a sync after an apply wrote %v", rep.Written)
	}
	if len(b.triggers.deleted) != 0 {
		t.Errorf("deleted %v", b.triggers.deleted)
	}
}

func TestTwoWriters_SyncThenApply(t *testing.T) {
	b := newBoth(t)
	res := consoleResource(t, b.box, consoleID, consoleName, "acme")
	// The tenant registry is there before config-sync can project anything.
	b.apply(t, exampleDir)
	other := newBoth(t)
	other.apply(t, exampleDir)
	for _, rel := range []string{connectionsPath, serversPath, integrationsPath} {
		if err := os.Remove(filepath.Join(b.out, rel)); err != nil {
			t.Fatal(err)
		}
	}
	b.sync(t, res)
	if rep := b.apply(t, exampleDir); !rep.OK() {
		t.Fatalf("%s", rep.Summary())
	}

	b.declaredStays(t)
	b.consoleStays(t)
	b.noCredentialInClear(t)
	// The order of the writers does not change what the files hold.
	other.sync(t, res)
	if b.registries(t) != other.registries(t) {
		t.Errorf("the files differ by the order of the writers:\n%s\n%s", b.registries(t), other.registries(t))
	}
}

func TestTwoWriters_BothAtOnce(t *testing.T) {
	b := newBoth(t)
	res := consoleResource(t, b.box, consoleID, consoleName, "acme")
	b.apply(t, exampleDir)
	set := load(t, exampleDir)
	for range 10 {
		var wg sync.WaitGroup
		wg.Go(func() {
			if _, err := apply.New(b.options("")).Run(t.Context(), set); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := apply.New(b.options(declarative.OriginConsole)).Sync(t.Context(), []declarative.ConsoleResource{res}); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		b.declaredStays(t)
		b.consoleStays(t)
		if t.Failed() {
			return
		}
		if err := os.Remove(filepath.Join(b.out, integrationsPath)); err != nil {
			t.Fatal(err)
		}
		// Each writer restores its own.
		b.sync(t, res)
		b.apply(t, exampleDir)
	}
}

func TestRun_WaitsForTheOtherWriter(t *testing.T) {
	b := newBoth(t)
	b.apply(t, exampleDir)
	entered, leave := make(chan struct{}), make(chan struct{})
	opts := b.options("")
	opts.SweepLinks = func(context.Context, string, []apply.IntegrationRef) error {
		close(entered)
		<-leave
		return nil
	}
	set := load(t, exampleDir)
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = apply.New(opts).Run(context.Background(), set) })
	<-entered

	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	_, err := apply.New(b.options(declarative.OriginConsole)).Sync(ctx, nil)
	close(leave)
	wg.Wait()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Sync while apply runs = %v, want it to wait", err)
	}
}

func TestTwoWriters_AnEmptyDirectoryAndTheTenantsReturn(t *testing.T) {
	b := newBoth(t)
	res := consoleResource(t, b.box, consoleID, consoleName, "acme")
	b.apply(t, exampleDir)
	b.sync(t, res)

	b.apply(t, t.TempDir())

	// `keelgate apply` leaves the console's items alone, the removed tenant's too.
	b.consoleStays(t)
	if b.entries(t, integrationsPath)["github-example-org"] != nil {
		t.Error("the declared integration of the removed tenant stays")
	}
	if slices.Contains(b.triggers.deleted, "triggersources/example/"+consoleName) {
		t.Fatal("apply pruned the console source")
	}

	if rep := b.sync(t, res); !rep.OK() {
		t.Fatalf("%s", rep.Summary())
	}
	b.consoleWithdrawn(t)
	// The source stays, with the triggers made on it: keelgate-triggers refuses its deliveries meanwhile.
	if !hasItem(b.triggers, "triggersources/example", consoleName) {
		t.Error("the console source of the removed tenant was deleted")
	}

	b.apply(t, exampleDir)
	b.sync(t, res)
	b.consoleStays(t)
}

func TestTwoWriters_SuspendedTenantAndBack(t *testing.T) {
	b := newBoth(t)
	res := consoleResource(t, b.box, consoleID, consoleName, "acme")
	b.apply(t, exampleDir)
	b.sync(t, res)
	suspended := t.TempDir()
	copyDir(t, exampleDir, suspended)
	tenant := filepath.Join(suspended, "tenant.yaml")
	text := strings.ReplaceAll(readFile(t, tenant), "\r\n", "\n")
	if err := os.WriteFile(tenant, []byte(strings.Replace(text, "spec:\n", "spec:\n  active: false\n", 1)), 0o600); err != nil {
		t.Fatal(err)
	}

	b.apply(t, suspended)
	b.sweeps = nil
	b.sync(t, res)

	b.consoleWithdrawn(t)
	if !hasItem(b.triggers, "triggersources/example", consoleName) {
		t.Error("the console source of the suspended tenant was deleted")
	}
	// The links of a suspended tenant are not swept.
	if len(b.sweeps) != 0 {
		t.Errorf("sweeps = %+v", b.sweeps)
	}

	// The tenant is back before the files hold the console entries again: apply's sweep names only declared ones,
	// and sweeps only those.
	b.apply(t, exampleDir)
	for _, s := range b.sweeps {
		if s.origin != "" {
			t.Errorf("apply swept origin %q", s.origin)
		}
	}
	b.sync(t, res)
	b.consoleStays(t)
}

func TestTwoWriters_PruneBothWays(t *testing.T) {
	b := newBoth(t)
	res := consoleResource(t, b.box, consoleID, consoleName, "acme")
	b.apply(t, exampleDir)
	b.sync(t, res)
	b.sweeps = nil

	b.apply(t, exampleDir)
	if len(b.triggers.deleted) != 0 {
		t.Fatalf("apply deleted %v", b.triggers.deleted)
	}

	// Disconnected in the console.
	b.sweeps = nil
	if rep := b.sync(t); !rep.OK() {
		t.Fatalf("%s", rep.Summary())
	}

	if !slices.Equal(b.triggers.deleted, []string{"triggersources/example/" + consoleName}) {
		t.Errorf("deleted %v, want the console source only", b.triggers.deleted)
	}
	if len(b.agents.deleted)+len(b.policy.deleted)+len(b.inference.deleted)+len(b.skills.deleted) != 0 {
		t.Error("a console run deleted from another service")
	}
	b.consoleGone(t)
	b.declaredStays(t)
	if len(b.sweeps) != 1 || b.sweeps[0].origin != declarative.OriginConsole || b.sweeps[0].keep == nil || len(b.sweeps[0].keep) != 0 {
		t.Errorf("sweeps = %+v", b.sweeps)
	}
}

func TestSync_WritesNoTenantAndNoOtherKind(t *testing.T) {
	b := newBoth(t)
	b.apply(t, exampleDir)
	applied := len(b.agents.applied) + len(b.policy.applied) + len(b.inference.applied) + len(b.skills.applied)

	rep := b.sync(t, consoleResource(t, b.box, consoleID, consoleName, "acme"))

	if got := len(b.agents.applied) + len(b.policy.applied) + len(b.inference.applied) + len(b.skills.applied); got != applied {
		t.Error("a console run applied to another service than triggers")
	}
	for _, rel := range rep.Written {
		if !slices.ContainsFunc([]string{"connections", "connection-secrets", "mcp-servers", "integrations", "integration-secrets"},
			func(dir string) bool { return strings.HasPrefix(filepath.ToSlash(rel), dir+"/") }) {
			t.Errorf("a console run wrote %s", rel)
		}
	}
}

func TestSync_WithoutConsoleItemsLeavesTheFilesAlone(t *testing.T) {
	b := newBoth(t)
	b.apply(t, exampleDir)
	before := b.registries(t)

	// It only says that nothing of the console is missing from the two lists the gateways prune by.
	want := []string{declarative.RegistryWritersFile(connectionsPath), declarative.RegistryWritersFile(serversPath)}
	if rep := b.sync(t); !slices.Equal(rep.Written, want) || !rep.OK() {
		t.Errorf("wrote %v, want %v\n%s", rep.Written, want, rep.Summary())
	}
	if rep := b.sync(t); len(rep.Written) != 0 || b.registries(t) != before {
		t.Errorf("a second run wrote %v, or the files changed", rep.Written)
	}
}

func TestTwoWriters_ANameOfTheOtherSide(t *testing.T) {
	declaredNamed := func(t *testing.T, name string) string {
		t.Helper()
		dir := t.TempDir()
		copyDir(t, exampleDir, dir)
		file := filepath.Join(dir, "integration.yaml")
		text := strings.ReplaceAll(readFile(t, file), "name: github-example-org", "name: "+name)
		text = strings.ReplaceAll(text, "integration: github-example-org", "integration: "+name)
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	t.Run("the console's stays", func(t *testing.T) {
		b := newBoth(t)
		res := consoleResource(t, b.box, consoleID, consoleName, "acme")
		b.apply(t, exampleDir)
		b.sync(t, res)

		rep := b.apply(t, declaredNamed(t, consoleName))

		got := status(rep, v1.KindIntegration, consoleName)
		if got.Status != apply.StatusRefused || !strings.Contains(got.Message, "added in the console") {
			t.Errorf("outcome = %+v", got)
		}
		b.consoleStays(t)
	})

	t.Run("the file's stays", func(t *testing.T) {
		b := newBoth(t)
		b.apply(t, exampleDir)
		res := consoleResource(t, b.box, consoleID, "github-example-org", "acme")

		rep := b.sync(t, res)

		got := status(rep, v1.KindIntegration, "github-example-org")
		if got.Status != apply.StatusRefused || !strings.Contains(got.Message, "declared in a file") {
			t.Errorf("outcome = %+v", got)
		}
		b.declaredStays(t)
		if len(b.sealedFiles(t)) != 0 || len(b.triggers.deleted) != 0 {
			t.Errorf("sealed %v, deleted %v", b.sealedFiles(t), b.triggers.deleted)
		}
	})

	t.Run("a standalone connection and MCP server", func(t *testing.T) {
		b := newBoth(t)
		b.apply(t, exampleDir)
		b.sync(t, consoleResource(t, b.box, consoleID, consoleName, "acme"))
		dir := t.TempDir()
		copyDir(t, exampleDir, dir)
		extra := `apiVersion: v1
kind: Secret
metadata: {name: s}
stringData: {k: v}
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Connection
metadata: {name: github-acme}
spec: {adapter: apikey, baseHost: api.example.test, secretRef: s, config: {headers: [{name: x-key}]}}
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: MCPServer
metadata: {name: github-acme, namespace: keelgate-system}
spec: {endpoint: "https://mcp.example.test"}
`
		if err := os.WriteFile(filepath.Join(dir, "extra.yaml"), []byte(extra), 0o600); err != nil {
			t.Fatal(err)
		}

		rep := b.apply(t, dir)

		for _, kind := range []string{v1.KindConnection, v1.KindMCPServer} {
			got := status(rep, kind, consoleName)
			if got.Status != apply.StatusRefused || !strings.Contains(got.Message, "console") {
				t.Errorf("%s = %+v", kind, got)
			}
		}
		b.consoleStays(t)
	})

	t.Run("the same GitHub owner", func(t *testing.T) {
		b := newBoth(t)
		b.apply(t, exampleDir)

		rep := b.sync(t, consoleResource(t, b.box, consoleID, consoleName, "example-org"))

		got := status(rep, v1.KindIntegration, consoleName)
		if got.Status != apply.StatusRefused || !strings.Contains(got.Message, "github-example-org") {
			t.Errorf("outcome = %+v", got)
		}
		if b.entries(t, connectionsPath)[consoleName] != nil {
			t.Error("the console connection was written")
		}
		b.declaredStays(t)
	})
}

func TestSync_AnUnreadableCredential(t *testing.T) {
	b := newBoth(t)
	b.apply(t, exampleDir)
	res := consoleResource(t, b.box, consoleID, consoleName, "acme")
	second := consoleResource(t, b.box, "7d0f0b1a-0c0f-4d0e-9d0a-6a7b8c9d0e1f", "github-other", "other")
	b.sync(t, res, second)
	broken := res
	broken.SealedCredentials = map[string]string{
		"private-key": res.SealedCredentials["private-key"], "client-secret": res.SealedCredentials["client-secret"],
		"webhook-secret": second.SealedCredentials["webhook-secret"], // sealed for another place
	}

	rep := b.sync(t, broken, second)

	got := status(rep, v1.KindIntegration, consoleName)
	if got.Status != apply.StatusRefused || got.Message != "The credential cannot be read. Enter it again." {
		t.Errorf("outcome = %+v", got)
	}
	fault, _ := b.entries(t, integrationsPath)[consoleName]["fault"].(map[string]any)
	if fault["kind"] != "failing" || fault["reason"] != "Credential cannot be read" {
		t.Errorf("fault = %v", fault)
	}
	if b.entries(t, connectionsPath)[consoleName] != nil {
		t.Error("the connection of the unreadable integration stays")
	}
	if ig := b.entries(t, integrationsPath)["github-other"]; ig == nil || ig["fault"] != nil {
		t.Errorf("the other integration = %v", ig)
	}
	if len(b.triggers.deleted) != 0 {
		t.Errorf("deleted %v: the source of an unreadable integration stays", b.triggers.deleted)
	}
	b.noCredentialInClear(t)
}

// A resource that does not decode keeps its source and its links, and does not stop the others.
func TestSync_ABadResource(t *testing.T) {
	b := newBoth(t)
	b.apply(t, exampleDir)
	res := consoleResource(t, b.box, consoleID, consoleName, "acme")
	b.sync(t, res)
	bad := res
	bad.Spec = json.RawMessage(`{"provider":"github","unknown":true}`)
	other := consoleResource(t, b.box, "7d0f0b1a-0c0f-4d0e-9d0a-6a7b8c9d0e1f", "github-other", "other")
	b.sweeps = nil

	rep := b.sync(t, bad, other)

	if got := status(rep, v1.KindIntegration, consoleName); got.Status != apply.StatusRefused {
		t.Errorf("outcome = %+v", got)
	}
	if got := status(rep, v1.KindIntegration, "github-other"); got.Status != apply.StatusApplied {
		t.Errorf("other = %+v", got)
	}
	if len(b.triggers.deleted) != 0 {
		t.Errorf("deleted %v", b.triggers.deleted)
	}
	if len(b.sweeps) != 1 || len(b.sweeps[0].keep) != 2 {
		t.Errorf("sweeps = %+v, want both links kept", b.sweeps)
	}
}

func TestRun_ACorruptRegistryFileIsNotOverwritten(t *testing.T) {
	for _, rel := range []string{connectionsPath, serversPath, integrationsPath} {
		t.Run(filepath.Base(rel), func(t *testing.T) {
			b := newBoth(t)
			res := consoleResource(t, b.box, consoleID, consoleName, "acme")
			b.apply(t, exampleDir)
			b.sync(t, res)
			const corrupt = `[{"name":"`
			if err := os.WriteFile(filepath.Join(b.out, rel), []byte(corrupt), 0o600); err != nil {
				t.Fatal(err)
			}

			_, applyErr := apply.New(b.options("")).Run(t.Context(), load(t, exampleDir))
			_, syncErr := apply.New(b.options(declarative.OriginConsole)).Sync(t.Context(), []declarative.ConsoleResource{res})

			if applyErr == nil || syncErr == nil {
				t.Errorf("apply = %v, sync = %v, want both refused", applyErr, syncErr)
			}
			if got := readFile(t, filepath.Join(b.out, rel)); got != corrupt {
				t.Errorf("the file was overwritten: %s", got)
			}
		})
	}
}

func TestSync_UnreadableTenantRegistryChangesNothing(t *testing.T) {
	b := newBoth(t)
	res := consoleResource(t, b.box, consoleID, consoleName, "acme")
	b.apply(t, exampleDir)
	b.sync(t, res)
	before := b.registries(t)
	if err := os.WriteFile(filepath.Join(b.out, apply.RegistryFile), []byte("tenants: ["), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := apply.New(b.options(declarative.OriginConsole)).Sync(t.Context(), []declarative.ConsoleResource{res})

	if err == nil || b.registries(t) != before || len(b.triggers.deleted) != 0 {
		t.Errorf("err = %v, deleted %v", err, b.triggers.deleted)
	}
}

func TestWatchConsole_AFailedFirstReadChangesNothing(t *testing.T) {
	b := newBoth(t)
	res := consoleResource(t, b.box, consoleID, consoleName, "acme")
	b.apply(t, exampleDir)
	b.sync(t, res)
	before := b.registries(t)

	var (
		calls    int
		versions []string
		log      bytes.Buffer
	)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	opts := b.options(declarative.OriginConsole)
	opts.Logger = logging.NewLoggerWithOutput(&log)
	err := apply.New(opts).WatchConsole(ctx, apply.SyncOptions{
		Poll: time.Millisecond,
		Fetch: func(_ context.Context, version string) (declarative.ConsoleResources, error) {
			calls++
			versions = append(versions, version)
			switch {
			case calls <= 3:
				if got := b.registries(t); got != before {
					t.Errorf("a failed read changed the files: %s", got)
				}
				return declarative.ConsoleResources{}, errors.New("connection refused")
			case calls == 4:
				return declarative.ConsoleResources{Version: "v1", Resources: []declarative.ConsoleResource{res}}, nil
			case calls == 6:
				// Disconnected.
				return declarative.ConsoleResources{Version: "v2", Resources: []declarative.ConsoleResource{}}, nil
			case calls > 7:
				cancel()
			}
			return declarative.ConsoleResources{Version: version, Unchanged: true}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(versions[:7], []string{"", "", "", "", "v1", "v1", "v2"}) {
		t.Errorf("versions asked = %v", versions)
	}
	b.consoleGone(t)
	for _, marker := range consoleMarkers {
		if strings.Contains(log.String(), marker) {
			t.Errorf("the log holds %s", marker)
		}
	}
}

func TestSync_NeedsTheKeyAndTheOrigin(t *testing.T) {
	b := newBoth(t)
	opts := b.options(declarative.OriginConsole)
	opts.Box = nil
	if _, err := apply.New(opts).Sync(t.Context(), nil); err == nil {
		t.Error("a sync without a key ran")
	}
	if _, err := apply.New(b.options("")).Sync(t.Context(), nil); err == nil {
		t.Error("a sync of the file origin ran")
	}
	opts = b.options(declarative.OriginConsole)
	opts.Logger = logging.NewLoggerWithOutput(io.Discard)
	if _, err := apply.New(opts).Run(t.Context(), load(t, exampleDir)); err == nil {
		t.Error("a file run of the console origin ran")
	}
}
