package agents

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

type fakeRepositoryResolver struct {
	res   skillsclient.RunSkills
	err   error
	calls [][]skillsclient.RepositoryRef
	// reader is the run of the last call.
	reader skillsclient.RepositoryReader
}

func (f *fakeRepositoryResolver) ResolveRepositories(_ context.Context, reader skillsclient.RepositoryReader, _ string, refs []skillsclient.RepositoryRef) (skillsclient.RunSkills, error) {
	f.calls, f.reader = append(f.calls, refs), reader
	return f.res, f.err
}

func repositoryFixture(t *testing.T) (*testServiceFacade, *mockRepository, *mockSMClient, *fakeRepositoryResolver) {
	t.Helper()
	f, repo, _, sm := schedulerService(t)
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	connections := write("connections.json", `[{"tenant_id":"t1","name":"github","adapter":"github_app","base_host":"github.com","config":{"owner":"Acme"}}]`)
	integrations := write("integrations.json", `[{"tenant_id":"t1","name":"acme-github","provider":"github","connection":"github"}]`)
	r := &fakeRepositoryResolver{}
	f.run.SetSkillResolver(&fakeSkillResolver{res: resolvedSkills()})
	f.run.SetRepositoryContent(r, NewConnectionCatalog(connections, f.run.logger), integrations, "https://github.com")
	return f, repo, sm, r
}

// The repositories of the run's direct sources and of its first message's tags are read, at most three, with an
// integration only where the agent may read the repository's contents.
func TestRunRepositories(t *testing.T) {
	f, repo, _, _ := repositoryFixture(t)
	at := *repo.agentTypes["at-1"]
	source := func(kind RunSourceKind, url string, origin RunSourceOrigin) RunSource {
		return RunSource{Kind: kind, URL: url, Origin: origin}
	}
	run := Run{ID: "run-1", Sources: []RunSource{
		source(RunSourcePullRequest, "https://github.com/Acme/Web/pull/3", ""),
		source(RunSourceRepository, "https://github.com/acme/web", RunSourceDirect),
		source(RunSourceRepository, "https://github.com/acme/inherited", RunSourceInherited),
		source(RunSourceRepository, "https://gitlab.com/acme/other", ""),
		source(RunSourceThread, "https://github.com/acme/thread", ""),
		source(RunSourceLink, "https://github.com/other/lib/commit/abc", ""),
	}}
	payload, err := json.Marshal(humanMessagePayload{Mentions: []Mention{
		{Kind: MentionRepository, URL: "https://github.com/acme/api"}, {Kind: MentionRepository, URL: "https://github.com/acme/fourth"}}})
	if err != nil {
		t.Fatal(err)
	}
	repo.events["run-1"] = []RunEvent{{RunID: "run-1", SequenceNo: 1, EventType: eventHumanMessage, Payload: payload}}
	connector := func(actions ...string) *EffectiveAccess {
		return &EffectiveAccess{Connectors: []Connector{{Connection: "github", Actions: actions}}}
	}
	want := []skillsclient.RepositoryRef{{Owner: "acme", Repo: "web", Integration: "acme-github"}, {Owner: "other", Repo: "lib"},
		{Owner: "acme", Repo: "api", Integration: "acme-github"}}
	if got := f.run.runRepositories(context.Background(), at, run, connector("contents:read")); !slices.Equal(got, want) {
		t.Errorf("repositories = %+v, want %+v", got, want)
	}
	// Without a connector that reads contents, only public repositories are read.
	for name, access := range map[string]*EffectiveAccess{"no connector": {}, "issues only": connector("issues:write")} {
		for _, r := range f.run.runRepositories(context.Background(), at, run, access) {
			if r.Integration != "" {
				t.Errorf("%s: %s/%s got the integration %s", name, r.Owner, r.Repo, r.Integration)
			}
		}
	}
	// A delegated run must not get past its delegator, whom nobody asked about here.
	at.IdentityMode = IdentityModeDelegated
	for _, r := range f.run.runRepositories(context.Background(), at, run, connector("contents:read")) {
		if r.Integration != "" {
			t.Errorf("delegated: %s/%s got the integration %s", r.Owner, r.Repo, r.Integration)
		}
	}
	off := false
	at.RepositoryContent = &off
	if got := f.run.runRepositories(context.Background(), at, run, nil); got != nil {
		t.Errorf("off: repositories = %+v", got)
	}
}

// A repository's plugin follows the catalog's and takes the repository's name on a clash. A repository that cannot
// be read is recorded and the run starts without it.
func TestResolveRunSkills_Repositories(t *testing.T) {
	f, _, _, resolver := repositoryFixture(t)
	f.run.SetSkillResolver(&fakeSkillResolver{res: pluginSkills(reviewPlugin())})
	clash := reviewPlugin()
	clash.Source, clash.Bundles, clash.Repository, clash.Commit = "repo", nil, "acme/web", "abc"
	resolver.res = skillsclient.RunSkills{Plugins: []skillsclient.RunPlugin{clash}, Skills: []skillsclient.RunSkill{{
		Marketplace: "repo", Path: "skills/s", Name: "s", Commit: "abc", Plugin: "review-kit", PluginSource: "repo",
		Files: manifest(skillsclient.SkillFile{Path: "SKILL.md", SHA: shaBody})}}}
	ref := skillsclient.RepositoryRef{Owner: "acme", Repo: "web"}
	at := AgentType{TenantID: "t1", Slug: "reviewer", Bundles: []string{"platform"}}
	got := f.run.resolveRunSkills(context.Background(), at, "run-1", ref)
	// The files are for this agent and this run only.
	if want := (skillsclient.RepositoryReader{TenantID: "t1", Agent: "agent:t1/reviewer", RunID: "run-1"}); resolver.reader != want {
		t.Errorf("reader = %+v, want %+v", resolver.reader, want)
	}
	if len(got.plugins) != 2 || got.plugins[1].Name != "acme-web" || got.plugins[1].Origin != "repository" || got.plugins[1].Repository != "acme/web" ||
		len(got.deliver) != 1 || got.deliver[0].Plugin != "acme-web" {
		t.Errorf("plugins = %+v, skills = %+v", got.plugins, got.deliver)
	}

	resolver.err = errors.New("slow")
	got = f.run.resolveRunSkills(context.Background(), AgentType{TenantID: "t1"}, "run-1", ref)
	var record skillsclient.RunSkills
	if err := json.Unmarshal(got.record, &record); err != nil || len(got.plugins) != 0 || len(record.Plugins) != 1 ||
		record.Plugins[0].Error != "repository_unavailable" || record.Plugins[0].Repository != "acme/web" {
		t.Errorf("record = %s, %v", got.record, err)
	}
}

// A repository's skill never takes the name of a catalog skill, on any harness.
func TestResolveRunSkills_RepositoryDoesNotShadow(t *testing.T) {
	for _, harness := range harnesses.IDs() {
		f, _, _, resolver := repositoryFixture(t)
		manifests := manifest(skillsclient.SkillFile{Path: "SKILL.md", SHA: shaBody})
		f.run.SetSkillResolver(&fakeSkillResolver{res: skillsclient.RunSkills{Skills: []skillsclient.RunSkill{
			{Marketplace: "m", Path: "pdf", Name: "pdf", Commit: "c", Files: manifests}}}})
		repo := reviewPlugin()
		repo.Source, repo.Name, repo.Bundles, repo.Repository, repo.Commit = "repository", "web", nil, "acme/web", "abc"
		resolver.res = skillsclient.RunSkills{Plugins: []skillsclient.RunPlugin{repo}, Skills: []skillsclient.RunSkill{
			{Marketplace: "repository", Path: ".claude/skills/pdf", Name: "pdf", Commit: "abc", Plugin: "web", PluginSource: "repository", Files: manifests}}}
		at := AgentType{TenantID: "t1", Slug: "reviewer", Framework: AgentFramework(harness), Bundles: []string{"platform"}}
		got := f.run.resolveRunSkills(context.Background(), at, "run-1", skillsclient.RepositoryRef{Owner: "acme", Repo: "web"})
		var record skillsclient.RunSkills
		if err := json.Unmarshal(got.record, &record); err != nil {
			t.Fatal(err)
		}
		// An empty Load means the skill loads under its name.
		if len(record.Skills) != 2 || record.Skills[0].Error != "" || record.Skills[0].Name != "pdf" || record.Skills[0].Load != "" {
			t.Errorf("%s: record = %+v, want the catalog's pdf under its own name", harness, record.Skills)
			continue
		}
		if theirs := record.Skills[1]; theirs.Load == "" || theirs.Load == "pdf" {
			t.Errorf("%s: the repository's skill = %+v", harness, theirs)
		}
	}
}

// Turned off: nothing is read, the session is told so and the digest changes. An agent that is on keeps the digest it had.
func TestStartClaimed_RepositoryContentOff(t *testing.T) {
	off, on := false, true
	for name, setting := range map[string]*bool{"default": nil, "on": &on, "off": &off} {
		f, repo, sm, resolver := repositoryFixture(t)
		repo.agentTypes["at-1"].RepositoryContent = setting
		run, err := f.run.StartRun(startCtx(), StartRunRequest{AgentTypeID: "at-1", InitialMessage: "go"})
		if err != nil {
			t.Fatal(err)
		}
		claimed, claimedAt := claimRun(repo, run.ID)
		claimed.Sources = []RunSource{{Kind: RunSourceRepository, URL: "https://github.com/acme/web"}}
		f.run.startClaimed(context.Background(), claimed, claimedAt)
		told := sm.sessions[0].RepositoryContent
		if name == "off" && (len(resolver.calls) != 0 || told == nil || *told) || name != "off" && (len(resolver.calls) != 1 || told != nil) {
			t.Errorf("%s: calls %v, repository_content %v", name, resolver.calls, told)
		}
	}
	at := digestAgent()
	digest := func() string {
		return agentConfigDigest(at, digestAccess(), digestGuardrails(at), true, "Keelgate", nil)
	}
	base := digest()
	at.RepositoryContent = &on
	if digest() != base {
		t.Error("turning the default on changed the digest")
	}
	at.RepositoryContent = &off
	if digest() == base {
		t.Error("turning it off kept the digest")
	}
}

func TestOptionalBool(t *testing.T) {
	for body, want := range map[string]struct {
		set   bool
		value string
	}{`{}`: {false, "nil"}, `{"repository_content":null}`: {true, "nil"}, `{"repository_content":false}`: {true, "false"}} {
		var req UpdateAgentTypeRequest
		if err := json.Unmarshal([]byte(body), &req); err != nil {
			t.Fatal(err)
		}
		value := "nil"
		if v := req.RepositoryContent.Value; v != nil {
			value = map[bool]string{true: "true", false: "false"}[*v]
		}
		if req.RepositoryContent.Set != want.set || value != want.value {
			t.Errorf("%s: set %t value %s", body, req.RepositoryContent.Set, value)
		}
	}
}

// The notes of a repository reach only a run whose agent reads that repository through a connection, also when the
// agent takes no files from its repositories.
func TestMemoryRepositories(t *testing.T) {
	f, repo, _, _ := repositoryFixture(t)
	off := false
	for name, tc := range map[string]struct {
		edit    func(*AgentType)
		actions []string
		want    []string
	}{
		"reads the contents":              {func(*AgentType) {}, []string{"contents:read"}, []string{"github.com/acme/web"}},
		"takes no files from it":          {func(at *AgentType) { at.RepositoryContent = &off }, []string{"contents:read"}, []string{"github.com/acme/web"}},
		"reads its issues alone":          {func(*AgentType) {}, []string{"issues:read"}, nil},
		"has no connection":               {func(*AgentType) {}, nil, nil},
		"works with the access of others": {func(at *AgentType) { at.IdentityMode = IdentityModeDelegated }, []string{"contents:read"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			at := *repo.agentTypes["at-1"]
			tc.edit(&at)
			// The other repository belongs to an owner that no connection covers.
			run := Run{ID: "run-1", Sources: []RunSource{{Kind: RunSourceIssue, URL: "https://github.com/Acme/Web/issues/3"},
				{Kind: RunSourceRepository, URL: "https://github.com/other/lib"}}}
			access := &EffectiveAccess{}
			if tc.actions != nil {
				access.Connectors = []Connector{{Connection: "github", Actions: tc.actions}}
			}
			if got := f.run.memoryRepositories(t.Context(), at, run, access); !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
