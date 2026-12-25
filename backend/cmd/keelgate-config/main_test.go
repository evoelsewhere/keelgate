package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

const exampleDir = "../../internal/platform/declarative/testdata/example"

func noEnv(string) string { return "" }

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		env  map[string]string
		want func(*testing.T, *options)
		err  string
	}{
		{"no arguments", nil, nil, nil, "usage"},
		{"unknown command", []string{"delete", "x"}, nil, nil, "unknown command"},
		{"no directory", []string{"apply"}, nil, nil, "give one directory"},
		{"validate cannot watch", []string{"validate", "--watch", "x"}, nil, nil, "does not watch"},
		{"token and file", []string{"apply", "--token", "a", "--token-file", "b", "x"}, nil, nil, "not both"},
		{"defaults", []string{"apply", "dir"}, nil, func(t *testing.T, o *options) {
			if !o.prune || o.watch || o.allowEmpty || o.dir != "dir" || o.agentsURL != defaultAgentsURL || o.out != defaultOut {
				t.Errorf("options = %+v", o)
			}
		}, ""},
		{"environment", []string{"apply", "dir"}, map[string]string{"KEELGATE_AGENTS_URL": "http://a", "KEELGATE_CONFIG_PRUNE": "false", "KEELGATE_CONFIG_WATCH": "true", "KEELGATE_CONFIG_ALLOW_EMPTY": "true"}, func(t *testing.T, o *options) {
			if o.agentsURL != "http://a" || o.prune || !o.watch || !o.allowEmpty {
				t.Errorf("options = %+v", o)
			}
		}, ""},
		{"flags win", []string{"apply", "--agents-url", "http://b", "--platform-mcp", "slack=https://mcp.test", "dir"}, map[string]string{"KEELGATE_AGENTS_URL": "http://a"}, func(t *testing.T, o *options) {
			if o.agentsURL != "http://b" || o.platformMCP["slack"] != "https://mcp.test" {
				t.Errorf("options = %+v", o)
			}
		}, ""},
		{"sync-console takes no directory", []string{"sync-console", "dir"}, nil, nil, "takes no directory"},
		{"sync-console needs an output", []string{"sync-console", "--out", ""}, nil, nil, "needs --out"},
		{"sync-console", []string{"sync-console"}, map[string]string{"KEELGATE_AGENTS_URL": "http://a"}, func(t *testing.T, o *options) {
			if o.command != cmdSyncConsole || o.agentsURL != "http://a" || o.out != defaultOut {
				t.Errorf("options = %+v", o)
			}
		}, ""},
		{"bad platform mcp", []string{"apply", "--platform-mcp", "nope", "dir"}, nil, nil, "provider=endpoint"},
		{"platform mcp from the environment", []string{"apply", "--platform-mcp", "slack=http://b/mcp", "dir"},
			map[string]string{"KEELGATE_CONFIG_PLATFORM_MCP": "slack=http://a/mcp, plane=http://p/mcp", "KEELGATE_CONFIG_KEELGATE_MCP": "http://mcp:8095/mcp"},
			func(t *testing.T, o *options) {
				if o.platformMCP["slack"] != "http://b/mcp" || o.platformMCP["plane"] != "http://p/mcp" || o.keelgateMCP != "http://mcp:8095/mcp" {
					t.Errorf("options = %+v", o)
				}
			}, ""},
		{"bad platform mcp in the environment", []string{"apply", "dir"}, map[string]string{"KEELGATE_CONFIG_PLATFORM_MCP": "nope"}, nil, "provider=endpoint"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			o, err := parse(tc.args, func(k string) string { return tc.env[k] }, &stderr)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error()+stderr.String(), tc.err) {
					t.Fatalf("err = %v, stderr = %q, want %q", err, stderr.String(), tc.err)
				}
				if exitCode(err) != 2 {
					t.Errorf("exit code = %d, want 2", exitCode(err))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tc.want(t, o)
		})
	}
}

func TestValidate(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run(t.Context(), []string{"validate", exampleDir}, noEnv, &out, &errOut); err != nil {
		t.Fatalf("validate: %v\n%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), "are valid") {
		t.Errorf("output = %q", out.String())
	}
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "a.yaml"), []byte("apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: Agent\nmetadata: {name: delegated}\nspec: {displayName: A, model: {family: f, name: m1}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := run(t.Context(), []string{"validate", bad}, noEnv, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "must not be delegated") || exitCode(err) != 1 {
		t.Errorf("validate of a bad directory: err = %v", err)
	}
}

// services is one fake server for every service: it keeps what is applied.
type services struct {
	mu      sync.Mutex
	items   map[string]map[string]declarative.Item
	auth    []string
	deleted []string
}

func (s *services) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auth = append(s.auth, r.Header.Get("Authorization"))
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	// <base path>/internal/declared/<kind>[/<tenant>[/<name>]]
	at := 0
	for i, p := range parts {
		if p == "declared" {
			at = i
		}
	}
	rest := parts[at+1:]
	w.Header().Set("Content-Type", "application/json")
	switch r.Method {
	case http.MethodPost:
		var item declarative.Item
		_ = json.NewDecoder(r.Body).Decode(&item)
		key := rest[0] + "/" + item.TenantID
		if s.items[key] == nil {
			s.items[key] = map[string]declarative.Item{}
		}
		s.items[key][item.Name] = item
		_ = json.NewEncoder(w).Encode(declarative.Result{Outcome: declarative.OutcomeProjected, ID: "id-" + item.Name, Ready: true})
	case http.MethodDelete:
		delete(s.items[rest[0]+"/"+rest[1]], rest[2])
		s.deleted = append(s.deleted, strings.Join(rest, "/"))
		w.WriteHeader(http.StatusNoContent)
	case http.MethodGet:
		var list []declarative.Declared
		if rest[0] == declarative.KindTenants {
			for k, byName := range s.items {
				if strings.HasPrefix(k, declarative.KindTenants+"/") {
					for n, it := range byName {
						list = append(list, declarative.Declared{Name: n, UID: it.UID})
					}
				}
			}
		} else {
			for n, it := range s.items[rest[0]+"/"+rest[1]] {
				list = append(list, declarative.Declared{Name: n, UID: it.UID})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": list})
	}
}

func TestApplyEndToEnd(t *testing.T) {
	svc := &services{items: map[string]map[string]declarative.Item{}}
	srv := httptest.NewServer(svc)
	t.Cleanup(srv.Close)
	out := t.TempDir()
	args := []string{"apply", "--out", out, "--retries", "0",
		"--agents-url", srv.URL, "--triggers-url", srv.URL + "/api/v1", "--policy-url", srv.URL + "/api/v1",
		"--inference-url", srv.URL + "/v1", "--skills-url", srv.URL, "--identity-url", "", "--token", "tok", exampleDir}
	var stdout, stderr bytes.Buffer
	if err := run(t.Context(), args, noEnv, &stdout, &stderr); err != nil {
		t.Fatalf("apply: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
	}
	for _, a := range svc.auth {
		if a != "Bearer tok" {
			t.Fatalf("a call carried %q, want the config token", a)
		}
	}
	for _, key := range []string{"agents/example", "environments/example", "triggers/example", "triggersources/example", "virtualmodels/_platform", "inferenceproviders/_platform", "policyroles/example", "skillbundles/example", "graders/example", "keelgatetenants/example"} {
		if len(svc.items[key]) == 0 {
			t.Errorf("nothing applied under %s", key)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "tenants.yaml")); err != nil {
		t.Errorf("no registry file: %v", err)
	}
	if !strings.Contains(stdout.String(), "applied") {
		t.Errorf("stdout = %q", stdout.String())
	}

	// Removing an agent from the directory deletes it from its service.
	dir := t.TempDir()
	for _, name := range []string{"tenant.yaml", "platform.yaml", "sandbox.yaml"} {
		b, _ := os.ReadFile(filepath.Join(exampleDir, name))
		_ = os.WriteFile(filepath.Join(dir, name), b, 0o644)
	}
	args[len(args)-1] = dir
	if err := run(t.Context(), args, noEnv, &stdout, &stderr); err != nil {
		t.Fatalf("second apply: %v\n%s", err, stdout.String())
	}
	if len(svc.items["agents/example"]) != 0 || len(svc.deleted) == 0 {
		t.Errorf("agents left %v, deleted %v", svc.items["agents/example"], svc.deleted)
	}
}

func TestApplyReportsWhatIsNotApplied(t *testing.T) {
	// A service that refuses every item.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(declarative.Result{Outcome: declarative.OutcomeInvalid, Message: "no"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
	}))
	t.Cleanup(srv.Close)
	var stdout, stderr bytes.Buffer
	err := run(t.Context(), []string{"apply", "--out", "", "--retries", "0", "--prune=false", "--identity-url", "",
		"--agents-url", srv.URL, "--triggers-url", srv.URL, "--policy-url", srv.URL, "--inference-url", srv.URL, "--skills-url", srv.URL,
		"--token", "t", exampleDir}, noEnv, &stdout, &stderr)
	if !errors.Is(err, ErrNotApplied) || exitCode(err) != 1 {
		t.Errorf("err = %v, want ErrNotApplied", err)
	}
	if !strings.Contains(stdout.String(), "Refused") {
		t.Errorf("stdout = %q", stdout.String())
	}
}

func TestNoTokenIsRefusedBeforeAnyCall(t *testing.T) {
	err := run(t.Context(), []string{"apply", "--identity-url", "", exampleDir}, noEnv, &bytes.Buffer{}, &bytes.Buffer{})
	if !errors.Is(err, ErrNoToken) {
		t.Errorf("err = %v, want ErrNoToken", err)
	}
}

func TestTokenFileIsReadOnEveryCall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	src, err := tokenSource(&options{tokenFile: path}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := src(context.Background()); got != "one" {
		t.Errorf("token = %q", got)
	}
	if err := os.WriteFile(path, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := src(context.Background()); got != "two" {
		t.Errorf("a rotated token = %q", got)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := src(context.Background()); err == nil {
		t.Error("an empty token file was accepted")
	}
}

func TestSyncConsole_NeedsTheSecretsKey(t *testing.T) {
	t.Setenv("KEELGATE_SECRETS_ENCRYPTION_KEY", "")
	var out, errOut bytes.Buffer

	err := run(t.Context(), []string{"sync-console", "--token", "t", "--out", t.TempDir()}, noEnv, &out, &errOut)

	if !errors.Is(err, secretbox.ErrKey) {
		t.Errorf("err = %v, want the key error", err)
	}
}

// sync-console reads the resources from keelgate-agents with its token and the last version, and stops with its context.
func TestSyncConsole_ReadsFromAgents(t *testing.T) {
	t.Setenv("KEELGATE_SECRETS_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var (
		mu       sync.Mutex
		versions []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/console-resources" || r.Header.Get("Authorization") != "Bearer t" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		mu.Lock()
		defer mu.Unlock()
		versions = append(versions, r.URL.Query().Get("version"))
		if len(versions) == 2 {
			cancel()
		}
		_, _ = w.Write([]byte(`{"version":"v1","unchanged":false,"resources":[]}`))
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer

	err := run(ctx, []string{"sync-console", "--token", "t", "--agents-url", srv.URL, "--identity-url", "",
		"--poll", "1ms", "--out", t.TempDir()}, noEnv, &out, &errOut)

	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(versions) < 2 || versions[0] != "" || versions[1] != "v1" {
		t.Errorf("versions = %q", versions)
	}
}
