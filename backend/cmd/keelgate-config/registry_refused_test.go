package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/egressgw"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/toolgateway"
)

const (
	deletedScope = "connection:second:read"
	// strangerKey is not the key of the install.
	installKey, strangerKey = 7, 8
)

// consoleConnection is a connection made in the console, its credential sealed with key.
func consoleConnection(t *testing.T, name string, key byte) declarative.ConsoleResource {
	t.Helper()
	box, err := secretbox.New(bytes.Repeat([]byte{key}, 32))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal(secretbox.ConsoleCredentialPlace(v1.KindConnection, "example", name, "credential"), []byte("test-only-key"))
	if err != nil {
		t.Fatal(err)
	}
	return consoleItem(t, v1.KindConnection, name, v1.ConnectionSpec{
		Adapter: "apikey", BaseHost: "api." + name + ".test", SecretRef: manifest.ConsoleSecretName, SecretKey: "credential",
	}, map[string]string{"credential": sealed})
}

// unreadable is the item with a credential that no longer opens.
func unreadable(item declarative.ConsoleResource) declarative.ConsoleResource {
	item.SealedCredentials = map[string]string{"credential": "not sealed with this key"}
	return item
}

// applyRefusing runs `keelgate apply` on the directory, which must refuse an item.
func (in *install) applyRefusing(t *testing.T) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	err := run(t.Context(), []string{"apply", "--out", in.out, "--retries", "0",
		"--agents-url", in.url, "--triggers-url", in.url, "--policy-url", in.url, "--inference-url", in.url, "--skills-url", in.url,
		"--identity-url", "", "--token", "t", in.dir}, noEnv, &stdout, &stderr)
	if !errors.Is(err, ErrNotApplied) {
		t.Fatalf("apply = %v, want an item refused\n%s%s", err, stdout.String(), stderr.String())
	}
}

// noneServed waits until the gateways publish no scope of the three items, and fails when one can still be used.
func (in *install) noneServed(t *testing.T, step string) {
	t.Helper()
	in.eventually(t, step, func() bool {
		egress, tools := in.published[egressgw.ServiceName].scopes, in.published[toolgateway.ServiceName].scopes
		return !slices.Contains(egress, declaredScope) && !slices.Contains(egress, consoleScope) && !slices.Contains(tools, consoleMCPScope)
	})
	for _, host := range []string{"api.stripe.example", "api.other.example", "api.acme-api.test", "api.acme.test"} {
		if got, err := in.conns.ListByHost(t.Context(), "example", host); !errors.Is(err, credentials.ErrConnectionNotFound) {
			t.Errorf("%s: %s is served by %v, %v", step, host, got, err)
		}
	}
	for _, s := range in.servers.Servers() {
		if s.Name == "acme-tools" {
			t.Errorf("%s: the MCP server is still served", step)
		}
	}
}

// Each writer leaves out an item it cannot serve now: `keelgate apply` one whose
// Secret is missing, config-sync one whose credential does not open. The item
// is out of use, its grants stay, and what was deleted beside it goes.
func TestRefusedItems_KeepTheirScopesUntilTheyAreDeleted(t *testing.T) {
	in := newInstall(t)
	in.granted[deletedScope] = true
	server := in.resources[1]
	acme, second := consoleConnection(t, "acme-api", installKey), consoleConnection(t, "second", installKey)
	in.setConsole("v1", acme, second, server)
	good, err := os.ReadFile(filepath.Join(in.dir, "stripe.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	served := func(step string) {
		t.Helper()
		in.publishes(t, step, egressgw.ServiceName, declaredScope)
		in.publishes(t, step, egressgw.ServiceName, consoleScope)
		in.publishes(t, step, toolgateway.ServiceName, consoleMCPScope)
	}
	refuse := func(version string) {
		t.Helper()
		// With the host it had, the connection would stay in service on the credential of the last apply.
		in.writeFile(t, filepath.Join(in.dir, "stripe.yaml"), `apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Connection
metadata: {name: stripe}
spec: {adapter: apikey, baseHost: api.other.example, secretRef: stripe, secretKey: key}
`)
		in.applyRefusing(t)
		in.setConsole(version, unreadable(acme), unreadable(server))
	}
	in.startGateways(t)
	in.apply(t, in.dir)
	in.startSync(t)
	served("at first")
	in.grants(t, "at first", declaredScope, consoleScope, consoleMCPScope, deletedScope)

	refuse("v2")
	in.noneServed(t, "refused")
	in.grants(t, "refused", declaredScope, consoleScope, consoleMCPScope)

	in.writeFile(t, filepath.Join(in.dir, "stripe.yaml"), string(good))
	in.apply(t, in.dir)
	in.setConsole("v3", acme, server)
	served("back")
	in.grants(t, "back", declaredScope, consoleScope, consoleMCPScope)

	refuse("v4")
	in.noneServed(t, "refused again")
	in.removals(t)
}

// The database of an install on a new host with another key: config-sync can
// open no credential from its first run on.
func TestNewHostWithAnotherKey_KeepsTheGrantsOfTheConsole(t *testing.T) {
	in := newInstall(t)
	in.setConsole("v1", consoleConnection(t, "acme-api", strangerKey), unreadable(in.resources[1]))
	in.startGateways(t)
	in.apply(t, in.dir)
	in.publishes(t, "after keelgate apply", egressgw.ServiceName, declaredScope)
	in.startSync(t)

	// Nobody declares the two that are gone, so the gateways did ask for the prune.
	in.grants(t, "after config-sync", declaredScope, consoleScope, consoleMCPScope)
}
