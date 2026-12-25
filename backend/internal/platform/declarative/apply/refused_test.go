package apply_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// refusedNames are the names a gateway reads beside the list at rel.
func (b *both) refusedNames(t *testing.T, rel string) []string {
	t.Helper()
	list, err := declarative.ReadRegistryList(filepath.Join(b.out, rel))
	if err != nil {
		t.Fatal(err)
	}
	return list.Refused
}

// expectRefused fails unless the lists name exactly these items as refused, and hold none of them.
func (b *both) expectRefused(t *testing.T, step string, connections, servers []string) {
	t.Helper()
	for rel, want := range map[string][]string{connectionsPath: connections, serversPath: servers} {
		if got := b.refusedNames(t, rel); !slices.Equal(got, want) {
			t.Errorf("%s: %s refused %v, want %v", step, rel, got, want)
		}
		for _, name := range want {
			if b.entries(t, rel)[name] != nil {
				t.Errorf("%s: %s holds the refused %q", step, rel, name)
			}
		}
	}
}

const resourceHead = "\n---\napiVersion: keelgate.evoelsewhere.asia/v1alpha1\n"

// Every way a run leaves out an item that is still there.
func TestRefusedItemsAreNamed_Files(t *testing.T) {
	const githubSpec = "spec: {provider: github, github: {appId: \"2\", installationId: 2, owner: other-org, " +
		"privateKeyRef: {name: nowhere, key: k}, webhookSecretRef: {name: nowhere, key: w}}}\n"
	for _, tc := range []struct {
		name, doc            string
		connections, servers []string
	}{
		{"a connection without its Secret", "kind: Connection\nmetadata: {name: mine}\nspec: {adapter: apikey, baseHost: api.mine.test, secretRef: nowhere, secretKey: k}\n",
			[]string{"mine"}, nil},
		{"a connection for the host of a console one", "kind: Connection\nmetadata: {name: mine}\nspec: {adapter: apikey, baseHost: api.acme.test, secretRef: nowhere, secretKey: k}\n",
			[]string{"mine"}, nil},
		{"an MCP server without its Secret", "kind: MCPServer\nmetadata: {name: mine}\nspec: {endpoint: https://mcp.mine.test, auth: {headers: [{name: Authorization, secretRef: {name: nowhere, key: k}}]}}\n",
			nil, []string{"mine"}},
		{"an integration without its Secret", "kind: Integration\nmetadata: {name: mine}\n" + githubSpec, []string{"mine"}, []string{"mine"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBoth(t)
			b.apply(t, exampleDir)
			b.sync(t, consoleItems(t, b.box)...)
			b.expectRefused(t, "before", nil, nil)

			dir := t.TempDir()
			copyDir(t, exampleDir, dir)
			extra := filepath.Join(dir, "extra.yaml")
			if err := os.WriteFile(extra, []byte(resourceHead+tc.doc), 0o600); err != nil {
				t.Fatal(err)
			}
			b.apply(t, dir)
			b.expectRefused(t, "refused", tc.connections, tc.servers)
			// The other writer keeps the names.
			b.sync(t, consoleItems(t, b.box)...)
			b.expectRefused(t, "after config-sync", tc.connections, tc.servers)

			if err := os.Remove(extra); err != nil {
				t.Fatal(err)
			}
			b.apply(t, dir)
			b.expectRefused(t, "deleted", nil, nil)
		})
	}
}

func TestRefusedItemsAreNamed_Console(t *testing.T) {
	unreadable := func(res declarative.ConsoleResource) declarative.ConsoleResource {
		res.SealedCredentials = maps.Clone(res.SealedCredentials)
		for field := range res.SealedCredentials {
			res.SealedCredentials[field] = "sealed with another key"
		}
		return res
	}
	undecodable := func(res declarative.ConsoleResource) declarative.ConsoleResource {
		res.Spec = []byte(`{"unknown": true}`)
		return res
	}
	b := newBoth(t)
	connection, server := consoleItems(t, b.box)[0], consoleItems(t, b.box)[1]
	integration := consoleResource(t, b.box, "i1", "acme-code", "acme-org")
	taken := itemResource(t, b.box, v1.KindConnection, "c2", "stripe", v1.ConnectionSpec{
		Adapter: "apikey", BaseHost: "api.taken.test", SecretRef: "console", SecretKey: "credential",
	}, map[string]string{"credential": consoleKey})
	b.apply(t, exampleDir)
	for _, tc := range []struct {
		name                 string
		items                []declarative.ConsoleResource
		connections, servers []string
	}{
		{"all served", []declarative.ConsoleResource{connection, server, integration}, nil, nil},
		{"credentials that do not open", []declarative.ConsoleResource{unreadable(connection), unreadable(server)}, []string{"acme-api"}, []string{"acme-tools"}},
		{"an integration whose credentials do not open", []declarative.ConsoleResource{connection, unreadable(integration)}, []string{"acme-code"}, []string{"acme-code"}},
		{"specs that cannot be read", []declarative.ConsoleResource{undecodable(connection), undecodable(server)}, []string{"acme-api"}, []string{"acme-tools"}},
		{"an integration whose spec cannot be read", []declarative.ConsoleResource{undecodable(integration)}, []string{"acme-code"}, []string{"acme-code"}},
		{"served again", []declarative.ConsoleResource{connection, server, integration}, nil, nil},
		{"all deleted", nil, nil, nil},
	} {
		b.sync(t, tc.items...)
		b.expectRefused(t, tc.name, tc.connections, tc.servers)
	}

	// The connection of the files holds this name, so it is served and refused at once.
	b.sync(t, taken)
	if got := b.refusedNames(t, connectionsPath); !slices.Equal(got, []string{"stripe"}) {
		t.Errorf("a name that is taken: refused %v", got)
	}
}

// Without the names nobody knows what the other writer refused, so the list is
// not complete until that writer has run again.
func TestRefusedItems_LostNamesStopThePrune(t *testing.T) {
	b := newBoth(t)
	b.apply(t, exampleDir)
	b.sync(t, consoleItems(t, b.box)...)
	list := filepath.Join(b.out, connectionsPath)
	complete := func(step string, want bool) {
		t.Helper()
		if got, err := declarative.ReadRegistryList(list); err != nil || got.Complete != want {
			t.Errorf("%s: complete = %v, %v, want %v", step, got.Complete, err, want)
		}
	}
	complete("both wrote", true)
	if err := os.WriteFile(declarative.RegistryRefusedFile(list), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	complete("the names cannot be read", false)
	b.apply(t, exampleDir)
	complete("keelgate apply ran", false)
	b.sync(t, consoleItems(t, b.box)...)
	complete("both ran", true)
}
