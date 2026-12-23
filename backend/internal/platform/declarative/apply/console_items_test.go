package apply_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/apply"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

var oauthPath = filepath.Join(apply.OAuthClientsDir, apply.OAuthClientsFile)

// itemResource is a console connection, MCP server or OAuth client as
// keelgate-agents hands it over. credentials maps a sealed field to its value.
func itemResource(t *testing.T, box *secretbox.Box, kind, id, name string, spec any, credentials map[string]string) declarative.ConsoleResource {
	t.Helper()
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	res := declarative.ConsoleResource{ID: id, TenantID: "example", Kind: kind, Name: name, Version: 1, Spec: raw, SealedCredentials: map[string]string{}}
	for field, value := range credentials {
		if res.SealedCredentials[field], err = box.Seal(secretbox.ConsoleCredentialPlace(kind, res.TenantID, name, field), []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	return res
}

func consoleItems(t *testing.T, box *secretbox.Box) []declarative.ConsoleResource {
	t.Helper()
	return []declarative.ConsoleResource{
		itemResource(t, box, v1.KindConnection, "c1", "acme-api", v1.ConnectionSpec{
			Adapter: "apikey", BaseHost: "api.acme.test", SecretRef: manifest.ConsoleSecretName, SecretKey: "credential",
		}, map[string]string{"credential": consoleKey}),
		itemResource(t, box, v1.KindMCPServer, "m1", "acme-tools", v1.MCPServerSpec{
			Endpoint: "https://mcp.acme.test", Auth: &v1.MCPServerAuth{Headers: []v1.MCPServerAuthHeader{
				{Name: "Authorization", Prefix: "Bearer ", SecretRef: v1.MCPServerSecretRef{Name: manifest.ConsoleSecretName, Key: "header-authorization"}},
			}},
		}, map[string]string{"header-authorization": consoleHook}),
		itemResource(t, box, v1.KindOAuthClient, "o1", "acme-app", v1.OAuthClientSpec{
			ClientID: "acme-app", RedirectURIs: []string{"https://app.acme.test/cb"},
		}, nil),
	}
}

// entriesOf reads a registry file by the value of key.
func entriesOf(t *testing.T, b *both, rel, key string) map[string]map[string]any {
	t.Helper()
	var list []map[string]any
	readJSON(t, filepath.Join(b.out, rel), &list)
	out := map[string]map[string]any{}
	for _, e := range list {
		name, _ := e[key].(string)
		out[name] = e
	}
	return out
}

// bothSides fails unless each of the three files holds the declared and the console item.
func bothSides(t *testing.T, b *both) {
	t.Helper()
	for _, c := range []struct{ rel, key, declared, console string }{
		{connectionsPath, "name", "stripe", "acme-api"},
		{serversPath, "name", "docs", "acme-tools"},
		{oauthPath, "client_id", "example-crm", "acme-app"},
	} {
		got := entriesOf(t, b, c.rel, c.key)
		if got[c.declared] == nil || got[c.declared]["origin"] != nil || got[c.console] == nil || got[c.console]["origin"] != "console" {
			t.Errorf("%s = %v", c.rel, got)
		}
	}
	sealed := map[string]string{}
	for _, dir := range []string{apply.ConnectionSecretsDir, apply.MCPServerSecretsDir} {
		files, err := os.ReadDir(filepath.Join(b.out, dir))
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
				t.Fatal(err)
			}
			sealed[dir] = string(plain)
		}
	}
	if sealed[apply.ConnectionSecretsDir] != consoleKey || sealed[apply.MCPServerSecretsDir] != consoleHook {
		t.Errorf("sealed files = %v", sealed)
	}
	b.noCredentialInClear(t)
}

func allFiles(t *testing.T, b *both) string {
	t.Helper()
	return readFile(t, filepath.Join(b.out, connectionsPath)) + readFile(t, filepath.Join(b.out, serversPath)) + readFile(t, filepath.Join(b.out, oauthPath))
}

func TestConsoleItems_BothWritersInBothOrders(t *testing.T) {
	applyFirst := newBoth(t)
	res := consoleItems(t, applyFirst.box)
	applyFirst.apply(t, exampleDir)
	if rep := applyFirst.sync(t, res...); !rep.OK() {
		t.Fatalf("%s", rep.Summary())
	}
	bothSides(t, applyFirst)
	for name, rep := range map[string]*apply.Report{"sync": applyFirst.sync(t, res...), "apply": applyFirst.apply(t, exampleDir)} {
		if len(rep.Written) != 0 {
			t.Errorf("a second %s wrote %v", name, rep.Written)
		}
	}

	syncFirst := newBoth(t)
	syncFirst.apply(t, exampleDir)
	for _, rel := range []string{connectionsPath, serversPath, oauthPath} {
		if err := os.Remove(filepath.Join(syncFirst.out, rel)); err != nil {
			t.Fatal(err)
		}
	}
	syncFirst.sync(t, res...)
	syncFirst.apply(t, exampleDir)
	bothSides(t, syncFirst)
	if allFiles(t, applyFirst) != allFiles(t, syncFirst) {
		t.Errorf("the files differ by the order of the writers:\n%s\n%s", allFiles(t, applyFirst), allFiles(t, syncFirst))
	}

	// An empty directory keeps the console's, and no console items keep the declared.
	applyFirst.sync(t)
	for _, rel := range []string{connectionsPath, serversPath, oauthPath} {
		if got := readFile(t, filepath.Join(applyFirst.out, rel)); strings.Contains(got, `"console"`) || len(got) < 10 {
			t.Errorf("%s after the console items were deleted = %s", rel, got)
		}
	}
	if files, err := os.ReadDir(filepath.Join(applyFirst.out, apply.MCPServerSecretsDir)); err != nil || len(files) != 1 {
		t.Errorf("mcp secrets = %v, %v", files, err)
	}
}

// A resource that cannot be read or is not the console's to make keeps nothing.
func TestConsoleItems_AnInvalidResourceKeepsNothing(t *testing.T) {
	b := newBoth(t)
	res := consoleItems(t, b.box)
	b.apply(t, exampleDir)
	b.sync(t, res...)

	broken := slices.Clone(res)
	broken[0].SealedCredentials = map[string]string{"credential": "keelgate-sealed:v1:nonsense"}
	broken[1].SealedCredentials = map[string]string{"header-authorization": res[0].SealedCredentials["credential"]}
	rep := b.sync(t, broken...)

	for kind, name := range map[string]string{v1.KindConnection: "acme-api", v1.KindMCPServer: "acme-tools"} {
		if got := status(rep, kind, name); got.Status != apply.StatusRefused {
			t.Errorf("%s = %+v", kind, got)
		}
	}
	if entriesOf(t, b, connectionsPath, "name")["acme-api"] != nil || entriesOf(t, b, serversPath, "name")["acme-tools"] != nil {
		t.Error("an unreadable item stays in service")
	}
	b.noCredentialInClear(t)

	other := itemResource(t, b.box, v1.KindConnection, "c2", "bot", v1.ConnectionSpec{
		Adapter: "slack_bot", SecretRef: manifest.ConsoleSecretName, SecretKey: "credential",
	}, map[string]string{"credential": consoleKey})
	if got := status(b.sync(t, other), v1.KindConnection, "bot"); got.Status != apply.StatusRefused {
		t.Errorf("an integration's adapter = %+v", got)
	}
}

func TestConsoleItems_AFileWinsAClientID(t *testing.T) {
	b := newBoth(t)
	b.apply(t, exampleDir)
	res := itemResource(t, b.box, v1.KindOAuthClient, "o1", "mine", v1.OAuthClientSpec{
		ClientID: "example-crm", RedirectURIs: []string{"https://other.test/cb"},
	}, nil)

	if got := status(b.sync(t, res), v1.KindOAuthClient, "mine"); got.Status != apply.StatusRefused {
		t.Errorf("outcome = %+v", got)
	}
	if got := readFile(t, filepath.Join(b.out, oauthPath)); strings.Contains(got, "other.test") {
		t.Errorf("oauth clients = %s", got)
	}
}
