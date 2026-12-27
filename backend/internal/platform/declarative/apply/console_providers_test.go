package apply_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/apply"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// The values of the form providers, each a marker that must not appear outside
// a sealed file.
var providerSecrets = map[string]string{
	"token": "marker-provider-token", "webhook-secret": "whsec_QW5vdGhlclNlY3JldEtleUZvclRlc3RzMTIzNDU2",
	"client-secret": "marker-provider-client-secret",
}

// providerSpecs are the resources a file declares and the console saves for
// the same values: the console's Secret is named "console".
var providerSpecs = map[string]string{
	"slack": `{"provider":"slack","displayName":"Engineering","slack":{"teamId":"T04E8R1LP",` +
		`"signingSecretRef":{"name":"console","key":"webhook-secret"},"botTokenRef":{"name":"console","key":"token"}},` +
		`"accountLinking":{"clientId":"app","clientSecretRef":{"name":"console","key":"client-secret"}},"endpoints":{}}`,
	"gitlab": `{"provider":"gitlab","displayName":"acme/platform","gitlab":{"group":"acme/platform",` +
		`"tokenRef":{"name":"console","key":"token"},"webhookSecretRef":{"name":"console","key":"webhook-secret"}},` +
		`"accountLinking":{"clientId":"app","clientSecretRef":{"name":"console","key":"client-secret"}},"endpoints":{"api":"https://git.acme.org"}}`,
	"plane": `{"provider":"plane","displayName":"acme","plane":{"workspaceSlug":"acme",` +
		`"apiTokenRef":{"name":"console","key":"token"},"webhookSecretRef":{"name":"console","key":"webhook-secret"}},` +
		`"accountLinking":{"clientId":"app","clientSecretRef":{"name":"console","key":"client-secret"}},"endpoints":{}}`,
	"atlassian": `{"provider":"atlassian","displayName":"acme.atlassian.net","atlassian":{"site":"acme.atlassian.net",` +
		`"cloudId":"0b6c1a52-7f0e-4c0b-9a55-0c0a4f1f2a11",` +
		`"apiKeyRef":{"name":"console","key":"token"},"webhookSecretRef":{"name":"console","key":"webhook-secret"}},` +
		`"accountLinking":{"clientId":"app","clientSecretRef":{"name":"console","key":"client-secret"}},"endpoints":{}}`,
	"servicenow": `{"provider":"servicenow","displayName":"acme.service-now.com","servicenow":{"instance":"acme.service-now.com",` +
		`"clientId":"app","clientSecretRef":{"name":"console","key":"token"}},"endpoints":{}}`,
}

// registered is what the registry holds of the integration named mine: its
// entries without what tells the origins apart, and its secrets, opened.
func (b *both) registered(t *testing.T) (map[string]map[string]any, map[string]string) {
	t.Helper()
	entries := map[string]map[string]any{}
	for _, rel := range []string{connectionsPath, serversPath, integrationsPath} {
		e := b.entries(t, rel)["mine"]
		for _, own := range []string{"origin", "uid", "webhook_path", "ready_since"} {
			delete(e, own)
		}
		entries[rel] = e
	}
	secrets := map[string]string{}
	for _, dir := range []string{apply.ConnectionSecretsDir, apply.IntegrationSecretsDir, "mcp-server-secrets"} {
		files, err := os.ReadDir(filepath.Join(b.out, dir))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			data := readFile(t, filepath.Join(b.out, dir, f.Name()))
			if secretbox.Sealed([]byte(data)) {
				plain, err := b.box.Open(secretbox.RegistryFilePlace(dir, f.Name()), data)
				if err != nil {
					t.Fatalf("open %s/%s: %v", dir, f.Name(), err)
				}
				data = string(plain)
			}
			secrets[dir+"/"+f.Name()] = data
		}
	}
	return entries, secrets
}

// A file item and a console item of a provider give the same registry entries,
// apart from the origin, the ids and the sealing of the credentials.
func TestTwoWriters_AProviderGivesTheSameEntries(t *testing.T) {
	tenant := readFile(t, filepath.Join(exampleDir, "tenant.yaml"))
	for provider, spec := range providerSpecs {
		t.Run(provider, func(t *testing.T) {
			platform := func(b *both, origin string) apply.Options {
				opts := b.options(origin)
				opts.PlatformMCP = map[string]string{"slack": "http://slack-mcp:8100/mcp", "servicenow": "http://slack-mcp:8100/servicenow/mcp"}
				return opts
			}

			fromFile := newBoth(t)
			dir := t.TempDir()
			secret, err := json.Marshal(providerSecrets)
			if err != nil {
				t.Fatal(err)
			}
			doc := tenant + "---\napiVersion: v1\nkind: Secret\n" +
				`metadata: {name: console, labels: {keelgate.evoelsewhere.asia/trigger-source: "true"}}` + "\n" +
				"stringData: " + string(secret) + "\n---\napiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: Integration\n" +
				"metadata: {name: mine}\nspec: " + spec + "\n"
			if err = os.WriteFile(filepath.Join(dir, "all.yaml"), []byte(doc), 0o600); err != nil {
				t.Fatal(err)
			}
			if rep := run(t, apply.New(platform(fromFile, "")), dir); !rep.OK() {
				t.Fatal(rep.Summary())
			}

			fromConsole := newBoth(t)
			only := t.TempDir()
			if err = os.WriteFile(filepath.Join(only, "tenant.yaml"), []byte(tenant), 0o600); err != nil {
				t.Fatal(err)
			}
			run(t, apply.New(platform(fromConsole, "")), only)
			res := declarative.ConsoleResource{
				ID: consoleID, TenantID: "example", Kind: v1.KindIntegration, Name: "mine", Version: 1, Spec: []byte(spec),
				SealedCredentials: map[string]string{},
			}
			for field, value := range maps.All(providerSecrets) {
				res.SealedCredentials[field], err = fromConsole.box.Seal(
					secretbox.ConsoleCredentialPlace(res.Kind, res.TenantID, res.Name, field), []byte(value))
				if err != nil {
					t.Fatal(err)
				}
			}
			rep, err := apply.New(platform(fromConsole, declarative.OriginConsole)).Sync(t.Context(), []declarative.ConsoleResource{res})
			if err != nil || !rep.OK() {
				t.Fatal(err, rep.Summary())
			}

			wantEntries, wantSecrets := fromFile.registered(t)
			gotEntries, gotSecrets := fromConsole.registered(t)
			if !reflect.DeepEqual(gotEntries, wantEntries) {
				t.Errorf("console entries = %v\nfile entries = %v", gotEntries, wantEntries)
			}
			if !maps.Equal(gotSecrets, wantSecrets) || len(gotSecrets) == 0 {
				t.Errorf("console secrets = %v\nfile secrets = %v", gotSecrets, wantSecrets)
			}
			// Nothing of the console's writer holds a credential in clear.
			err = filepath.WalkDir(fromConsole.out, func(path string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil || d.IsDir() {
					return walkErr
				}
				text := readFile(t, path)
				for _, value := range providerSecrets {
					if strings.Contains(text, value) {
						t.Errorf("%s holds a credential", path)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
