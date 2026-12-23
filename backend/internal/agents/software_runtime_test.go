package agents

import (
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
)

func softwareProvisioner() *RuntimeProvisioner {
	cfg := testRuntimeConfig()
	cfg.SoftwareImagePrefix, cfg.SoftwareImageTag = "registry.test/keelgate-", "v1"
	return &RuntimeProvisioner{cfg: cfg}
}

func resolved(t *testing.T, names ...string) software.Resolved {
	t.Helper()
	selection := make([]software.Selection, len(names))
	for i, n := range names {
		selection[i] = software.Selection{Name: n}
	}
	r, err := software.Resolve(selection)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func envOf(req dockerruntime.SandboxRequest, name string) string {
	for _, e := range req.Env {
		if v, ok := strings.CutPrefix(e, name+"="); ok {
			return v
		}
	}
	return ""
}

func TestAddSoftwareBuildsTheRequest(t *testing.T) {
	t.Parallel()
	req := dockerruntime.SandboxRequest{Env: []string{"WORKSPACE=/w"}}
	spec := SandboxSpec{
		Software:  resolved(t, "postgresql"),
		Variables: []software.Variable{{Name: "LOG_LEVEL", Value: "debug"}, {Name: "WORKSPACE", Value: "/elsewhere"}},
	}
	if err := softwareProvisioner().addSoftware(&req, spec); err != nil {
		t.Fatal(err)
	}
	password := envOf(req, softwarePasswordEnv)
	if len(password) != 24 || req.PasswordEnv != softwarePasswordEnv {
		t.Fatalf("password %q in %q", password, req.PasswordEnv)
	}
	for name, want := range map[string]string{
		"DATABASE_URL":        "postgresql://dev:" + password + "@localhost:5432/dev",
		software.PathVariable: "/opt/keelgate/software/postgresql-client/exports",
		"NO_PROXY":            "localhost,127.0.0.1,::1",
		"LOG_LEVEL":           "debug",
		"WORKSPACE":           "/w",
	} {
		if got := envOf(req, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if len(req.Services) != 1 || len(req.Tools) != 1 {
		t.Fatalf("services %v, tools %v", req.Services, req.Tools)
	}
	s := req.Services[0]
	if s.Image != "pgvector/pgvector@sha256:63e9cea029fb69c2afb405eadc3e39e40d0619028d7745d203c04fd3352d3f2d" ||
		s.Memory != 512<<20 || !slices.Equal(s.Ports, []int{5432}) || !slices.Contains(s.Env("pw"), "POSTGRES_PASSWORD=pw") {
		t.Errorf("service = %+v", s)
	}
	tool := req.Tools[0]
	if tool.Image != "registry.test/keelgate-software-postgresql-client-18:v1" || tool.Target != "/opt/keelgate/software/postgresql-client" {
		t.Errorf("tool = %+v", tool)
	}
}

// A sandbox without software is asked for as before, apart from the environment's own variables.
func TestAddSoftwareWithoutSoftwareAddsNothing(t *testing.T) {
	t.Parallel()
	req := dockerruntime.SandboxRequest{Env: []string{"WORKSPACE=/w"}}
	if err := softwareProvisioner().addSoftware(&req, SandboxSpec{}); err != nil {
		t.Fatal(err)
	}
	if len(req.Env) != 1 || req.Services != nil || req.Tools != nil || req.Software != "" || req.PasswordEnv != "" {
		t.Errorf("request = %+v", req)
	}
}

func TestSoftwareGuideDescribesTheSandboxAsItWasBuilt(t *testing.T) {
	t.Parallel()
	built, now := resolved(t, "redis"), resolved(t, "postgresql")
	record, err := softwareRecord(built)
	if err != nil {
		t.Fatal(err)
	}
	guide := softwareGuide(SandboxSpec{Software: now}, dockerruntime.SandboxResult{
		Software: record, Password: "pw",
		Problems: []dockerruntime.ServiceProblem{{Name: "redis", Reason: "it stopped with exit code 1", Restarted: true}},
	})
	if !strings.Contains(guide, "## Redis 8 on localhost:6379") || !strings.Contains(guide, "exit code 1") || strings.Contains(guide, "PostgreSQL") {
		t.Errorf("guide:\n%s", guide)
	}
	if got := softwareGuide(SandboxSpec{Software: now}, dockerruntime.SandboxResult{}); got != "" {
		t.Errorf("a sandbox built without software: %q", got)
	}
}

func TestServiceImageDropsTheTag(t *testing.T) {
	t.Parallel()
	for tag, want := range map[string]string{
		"redis:8-alpine":                 "redis@d",
		"ghcr.io/dexidp/dex:v2":          "ghcr.io/dexidp/dex@d",
		"registry.test:5000/team/server": "registry.test:5000/team/server@d",
	} {
		if got := serviceImage(software.Version{Tag: tag, Digest: "d"}); got != want {
			t.Errorf("%s: %s, want %s", tag, got, want)
		}
	}
}

func TestCapabilitiesBriefNamesTheSoftware(t *testing.T) {
	t.Parallel()
	plain := renderCapabilitiesBrief(&EffectiveAccess{Environments: []EnvironmentAccess{{Slug: "a", Default: true}}}, testWorkspaceDir, false, "Acme")
	none := renderCapabilitiesBrief(&EffectiveAccess{}, testWorkspaceDir, false, "Acme")
	if plain != none || !strings.Contains(plain, "\n"+software.DockerSentence+"\n") || strings.Contains(plain, software.ComposeSentence) {
		t.Errorf("an environment without software adds only the Docker sentence:\n%s", plain)
	}
	brief := renderCapabilitiesBrief(&EffectiveAccess{Environments: []EnvironmentAccess{
		{Slug: "tools", Software: "Java 21"},
		{Slug: "bare"},
		{Slug: "web", Default: true, Software: "PostgreSQL 18, Redis 8", Services: true},
	}}, testWorkspaceDir, false, "Acme")
	want := software.DockerSentence + " " + software.ComposeSentence + "\n" +
		"Your environments start with this software, so do not install it:\n" +
		"- `web` (default): PostgreSQL 18, Redis 8\n- `bare`: no extra software\n- `tools`: Java 21\n" +
		software.RestartSentence + "\n"
	if !strings.Contains(brief, want) {
		t.Errorf("brief:\n%s", brief)
	}
}
