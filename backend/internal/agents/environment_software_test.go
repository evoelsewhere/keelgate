package agents

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

func selection(names ...string) []software.Selection {
	out := make([]software.Selection, len(names))
	for i, n := range names {
		out[i] = software.Selection{Name: n}
	}
	return out
}

func TestCheckEnvironmentSoftware(t *testing.T) {
	for _, tc := range []struct {
		name     string
		software []software.Selection
		disabled []string
		wantErr  string
	}{
		{name: "none"},
		{name: "known", software: selection("postgresql", "redis")},
		{name: "unknown", software: selection("oracle"), wantErr: `unknown software: "oracle"`},
		{name: "twice", software: selection("redis", "redis"), wantErr: "chosen twice"},
		{name: "turned off", software: selection("redis"), disabled: []string{"redis"}, wantErr: "Redis is turned off"},
		{name: "a tool that comes with a service may be off", software: selection("redis"), disabled: []string{"redis-client"}},
		{name: "a version that is not there", software: []software.Selection{{Name: "redis", Version: "2"}}, wantErr: `Redis has no version "2"`},
		{name: "too little memory", software: []software.Selection{{Name: "redis", Memory: "1Mi"}}, wantErr: "at least 128Mi"},
	} {
		env := Environment{Software: tc.software}
		_, err := checkSoftware(&env, software.Default(), SoftwarePolicy{Disabled: tc.disabled})
		if (tc.wantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
			t.Errorf("%s: error = %v, want %q", tc.name, err, tc.wantErr)
		}
	}
}

// A saved choice names its version, so that a later release's default does not move it.
func TestCheckEnvironmentSoftwarePinsTheVersion(t *testing.T) {
	env := Environment{Software: []software.Selection{{Name: "postgresql"}, {Name: "redis", Memory: "256Mi"}}}
	resolved, err := checkSoftware(&env, software.Default(), SoftwarePolicy{})
	if err != nil {
		t.Fatal(err)
	}
	want := []software.Selection{{Name: "postgresql", Version: "18"}, {Name: "redis", Version: "8", Memory: "256Mi"}}
	if !slices.Equal(env.Software, want) {
		t.Errorf("software = %+v, want %+v", env.Software, want)
	}
	if got := resolved.Memory(); got != (512+256)<<20 {
		t.Errorf("memory = %d", got)
	}
}

func TestSoftwareTerms(t *testing.T) {
	entry := software.Entry{Name: "sql-server", Terms: "https://example.com/terms"}
	for _, tc := range []struct {
		policy SoftwarePolicy
		want   bool
	}{
		{SoftwarePolicy{}, false},
		{SoftwarePolicy{AcceptedTerms: []string{"sql-server"}}, true},
		{SoftwarePolicy{AcceptedTerms: []string{"sql-server"}, Disabled: []string{"sql-server"}}, false},
	} {
		if got := tc.policy.Enabled(entry); got != tc.want {
			t.Errorf("Enabled(%+v) = %v, want %v", tc.policy, got, tc.want)
		}
	}
}

func TestCheckVariables(t *testing.T) {
	v := func(name, value string) software.Variable { return software.Variable{Name: name, Value: value} }
	// Built from parts, so that the repository's secret scan finds no key here.
	token := "ghp_" + strings.Repeat("a1", 18)
	for _, tc := range []struct {
		name      string
		variables []software.Variable
		wantErr   string
	}{
		{name: "plain", variables: []software.Variable{v("LOG_LEVEL", "debug"), v("APP_URL", "http://localhost:3000")}},
		{name: "bad name", variables: []software.Variable{v("1X", "y")}, wantErr: "is not a variable name"},
		{name: "twice", variables: []software.Variable{v("A", "1"), v("A", "2")}, wantErr: "is set twice"},
		{name: "loader", variables: []software.Variable{v("LD_PRELOAD", "x")}, wantErr: "is set by the platform"},
		{name: "platform", variables: []software.Variable{v("https_proxy", "x")}, wantErr: "is set by the platform"},
		{name: "platform prefix", variables: []software.Variable{v("KEELGATE_SOFTWARE_PATH", "x")}, wantErr: "is set by the platform"},
		{name: "software", variables: []software.Variable{v("DATABASE_URL", "x")}, wantErr: "is set by PostgreSQL"},
		{name: "token", variables: []software.Variable{v("TOKEN", token)}, wantErr: "looks like a key"},
		{name: "private key", variables: []software.Variable{v("K", "-----BEGIN RSA "+"PRIVATE KEY-----\nabc")}, wantErr: "looks like a key"},
		{name: "too long", variables: []software.Variable{v("BIG", strings.Repeat("x", maxVariableBytes+1))}, wantErr: "longer than"},
	} {
		env := Environment{Software: selection("postgresql"), Variables: tc.variables}
		resolved, err := checkSoftware(&env, software.Default(), SoftwarePolicy{})
		if err != nil {
			t.Fatal(err)
		}
		err = checkVariables(tc.variables, resolved)
		if (tc.wantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
			t.Errorf("%s: error = %v, want %q", tc.name, err, tc.wantErr)
		}
		if err != nil && strings.Contains(err.Error(), token) {
			t.Errorf("%s: the error repeats the value", tc.name)
		}
	}
}

func TestEnvironmentServiceSoftware(t *testing.T) {
	store := &fakeEnvStore{envs: map[string]Environment{}}
	svc := newEnvironmentService(store, &mockRuntime{})
	svc.cfg.Server = func() ServerFigures { return server(4, 16*testGiB, 14*testGiB) }
	ctx := withTenantCtx(context.Background(), "t-1")

	env, err := svc.CreateEnvironment(ctx, EnvironmentRequest{
		Name: "Web", Size: size("2", "4Gi", "10Gi"), Software: selection("postgresql", "redis"),
		Variables: []software.Variable{{Name: "LOG_LEVEL", Value: "debug"}}, SetupScript: "make deps\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if env.Fit == nil || !env.Fit.OK || env.SoftwareMemory != 640<<20 || !strings.Contains(env.AgentGuide, "PostgreSQL 18 on localhost:5432") {
		t.Errorf("fit %+v, software memory %d, guide %q", env.Fit, env.SoftwareMemory, env.AgentGuide)
	}

	// The software counts against the largest size.
	_, err = svc.CreateEnvironment(ctx, EnvironmentRequest{Name: "Big", Size: size("2", "13Gi", "10Gi"), Software: selection("postgresql")})
	if !errors.Is(err, ErrInvalidEnvironment) || !strings.Contains(err.Error(), "memory with its software") {
		t.Errorf("over the largest size: %v", err)
	}

	// A server that shrank marks the environment.
	svc.cfg.Server = func() ServerFigures { return server(1, 8*testGiB, 6*testGiB) }
	got, err := svc.GetEnvironment(ctx, env.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Fit == nil || got.Fit.OK || !strings.Contains(got.Fit.Reason, "this server has 1") {
		t.Errorf("fit = %+v", got.Fit)
	}
}

// A run is told why its environment cannot run here, before the runtime is asked for room.
func TestSandboxSpecSoftwareAndServerFit(t *testing.T) {
	rt := &mockRuntime{sandboxImages: map[string]*si.SandboxImage{si.BaseName: validSandboxImage(si.BaseName, "r.test/base:1", "sha256:base")}}
	svc := &RunService{images: rt, cfg: RunServiceConfig{Server: func() ServerFigures { return server(2, 8*testGiB, 6*testGiB) }}}
	env := Environment{
		Slug: "web", SandboxImage: si.BaseName, Size: size("2", "4Gi", "10Gi"), Software: selection("postgresql"),
		Variables: []software.Variable{{Name: "A", Value: "1"}}, SetupScript: "true",
	}
	spec, err := svc.sandboxSpec(context.Background(), "t-1", env)
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Software.Services) != 1 || len(spec.Software.Tools) != 1 || spec.SetupScript != "true" || len(spec.Variables) != 1 {
		t.Errorf("spec = %+v", spec)
	}
	env.Size.Memory = "5Gi"
	if _, err = svc.sandboxSpec(context.Background(), "t-1", env); !errors.Is(err, ErrEnvironmentUnfit) {
		t.Errorf("over the server: %v", err)
	}
}

type fakeSoftwareHost struct{}

func (fakeSoftwareHost) SoftwareOnHost(_ context.Context, e software.Entry, _ software.Version) (bool, bool) {
	return true, e.Name == "redis"
}

func TestSoftwareCatalog(t *testing.T) {
	svc := newEnvironmentService(&fakeEnvStore{envs: map[string]Environment{}}, &mockRuntime{})
	svc.cfg.SoftwarePolicy = func() SoftwarePolicy { return SoftwarePolicy{Disabled: []string{"postgresql"}} }
	svc.softwareHost = fakeSoftwareHost{}
	view := svc.SoftwareCatalog(context.Background())

	byName := map[string]SoftwareView{}
	for _, e := range view.Software {
		byName[e.Name] = e
	}
	pg, redis := byName["postgresql"], byName["redis"]
	if pg.Enabled || !pg.TurnedOff || !pg.TermsAccepted || pg.MemoryBytes != 512<<20 || pg.Port != 5432 || pg.Versions[0].OnHost != nil {
		t.Errorf("postgresql = %+v", pg)
	}
	if !slices.Contains(pg.Variables, "DATABASE_URL") || pg.Kind != "service" {
		t.Errorf("postgresql = %+v", pg)
	}
	if !redis.Enabled || redis.Versions[0].OnHost == nil || !*redis.Versions[0].OnHost {
		t.Errorf("redis = %+v", redis)
	}
	if len(view.Templates) == 0 || view.Templates[0].Name != "web-app" || view.Templates[0].SandboxImage != "keelgate-node" {
		t.Errorf("templates = %+v", view.Templates)
	}
}
