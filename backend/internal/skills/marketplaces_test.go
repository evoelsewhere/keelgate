package skills

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/egressgateway"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/marketplace"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// memMarketplaces is an in-memory console Marketplace repository.
type memMarketplaces struct {
	mu   sync.Mutex
	rows []ConsoleMarketplace
}

func (m *memMarketplaces) index(tenantID, slug string) int {
	return slices.IndexFunc(m.rows, func(r ConsoleMarketplace) bool { return r.TenantID == tenantID && r.Slug == slug })
}

func (m *memMarketplaces) AllMarketplaces(context.Context) ([]ConsoleMarketplace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.rows), nil
}

func (m *memMarketplaces) GetMarketplace(_ context.Context, tenantID, slug string) (*ConsoleMarketplace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.index(tenantID, slug); i >= 0 {
		row := m.rows[i]
		return &row, nil
	}
	return nil, ErrMarketplaceNotFound
}

func (m *memMarketplaces) CreateMarketplace(_ context.Context, row ConsoleMarketplace) (*ConsoleMarketplace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.ContainsFunc(m.rows, func(r ConsoleMarketplace) bool {
		return r.TenantID == row.TenantID && (r.Slug == row.Slug || strings.EqualFold(r.Owner+"/"+r.Repo, row.Owner+"/"+row.Repo))
	}) {
		return nil, ErrMarketplaceExists
	}
	row.ID, row.UpdatedAt = row.Slug, time.Unix(1, 0)
	m.rows = append(m.rows, row)
	return &row, nil
}

func (m *memMarketplaces) UpdateMarketplace(_ context.Context, row ConsoleMarketplace, readAt time.Time) (*ConsoleMarketplace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.index(row.TenantID, row.Slug)
	if i < 0 {
		return nil, ErrMarketplaceNotFound
	}
	if !m.rows[i].UpdatedAt.Equal(readAt) {
		return nil, ErrMarketplaceChanged
	}
	row.UpdatedAt = readAt.Add(time.Second)
	m.rows[i] = row
	return &row, nil
}

func (m *memMarketplaces) DeleteMarketplace(_ context.Context, tenantID, slug string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.index(tenantID, slug)
	if i < 0 {
		return ErrMarketplaceNotFound
	}
	m.rows = slices.Delete(m.rows, i, i+1)
	return nil
}

// mintCall is one token the service asked for.
type mintCall struct {
	tenant, connection, repo, permissions string
}

// fakeRepoMinter records mints. errs answers a mint of these permissions.
type fakeRepoMinter struct {
	mu    sync.Mutex
	errs  map[string]error
	calls []mintCall
}

func (f *fakeRepoMinter) MintRepositoryToken(_ context.Context, tenantID, connection string, repo *egressgateway.Repository, permissions map[string]string) (egressgateway.Token, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	call := mintCall{tenant: tenantID, connection: connection}
	if repo != nil {
		call.repo = repo.Owner + "/" + repo.Name
	}
	for k, v := range permissions {
		call.permissions = k + ":" + v
	}
	f.calls = append(f.calls, call)
	if err := f.errs[call.permissions]; err != nil {
		return egressgateway.Token{}, err
	}
	return egressgateway.Token{Token: "ghs_secret-token", ExpiresAt: time.Now().Add(time.Hour)}, nil
}

type authoringFor map[string]bool

func (a authoringFor) APIAuthoringEnabled(tenantID string) bool { return !a[tenantID] }

type consoleFixture struct {
	t        *testing.T
	handler  http.Handler
	signer   *testSigner
	eval     *fakeEvaluator
	store    *memMarketplaces
	bundles  *memBundles
	minter   *fakeRepoMinter
	github   *fakeGitHub
	registry *Registry
	locked   authoringFor
}

const testIntegrations = `[
	{"tenant_id":"example","name":"acme","provider":"github","connection":"acme","api_url":"https://api.github.com"},
	{"tenant_id":"example","name":"ghes","provider":"github","connection":"ghes","api_url":"https://ghes.example.com/api/v3"},
	{"tenant_id":"example","name":"chat","provider":"slack","connection":"chat"},
	{"tenant_id":"other","name":"theirs","provider":"github","connection":"theirs"}
]`

// newConsoleFixture serves the real registry, writer and controllers. The
// tenant "example" declares the Marketplace "declared" of example-org/declared.
func newConsoleFixture(t *testing.T) *consoleFixture {
	t.Helper()
	ctx, logger, dir := context.Background(), discard(), t.TempDir()
	declared, err := json.Marshal(marketplace.File{Tenants: []marketplace.Tenant{{ID: "example", Marketplaces: []marketplace.Marketplace{
		{Slug: "declared", Origin: originInternal, Owner: "example-org", Repo: "declared"},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"marketplaces.json": declared, "integrations.json": []byte(testIntegrations)} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f := &consoleFixture{
		t: t, store: &memMarketplaces{}, bundles: newMemBundles(), minter: &fakeRepoMinter{}, github: sampleRepo(),
		eval: &fakeEvaluator{allow: true}, signer: newTestSigner(t), locked: authoringFor{},
	}
	f.registry, err = NewRegistry(ctx, filepath.Join(dir, "marketplaces.json"), dir, &fakeMinter{}, logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.registry.UseConsole(ctx, ConsoleSources{
		Store: f.store, IntegrationsPath: filepath.Join(dir, "integrations.json"), GitHubAPI: "https://api.github.com", Minter: f.minter,
	}); err != nil {
		t.Fatal(err)
	}
	crawler := NewCrawler(f.github, testLimits, logger)
	svc := NewService(f.registry, newMemStore(), crawler, time.Hour, 0, logger)
	svc.background = inPlace
	writer := NewMarketplaceWriter(f.store, f.registry, crawler, f.bundles, f.locked, NewPolicyAccess(f.eval))
	bundles := NewBundleService(f.bundles, f.registry, svc, RunLimits{}, logger)
	f.handler = api.NewAPI(ctx, logger).Server(ctx, 0, "/", nil,
		NewController(logger, svc, f.signer.verifier, f.eval, noBlocklist{}),
		NewMarketplaceController(logger, writer, f.signer.verifier, f.eval, noBlocklist{}),
		NewBundleController(logger, bundles, f.signer.verifier, f.eval, noBlocklist{}),
	).Handler
	return f
}

// do sends a request as a person of tenant and returns the status and body.
func (f *consoleFixture) do(tenant, method, target, body string) (int, string) {
	f.t.Helper()
	r := httptest.NewRequest(method, "/v1"+target, io.NopCloser(strings.NewReader(body)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+f.signer.sign(token.KeelgateClaims{TenantID: tenant, PrincipalType: token.PrincipalTypeHuman}))
	rr := httptest.NewRecorder()
	f.handler.ServeHTTP(rr, r)
	if strings.Contains(rr.Body.String(), "ghs_secret-token") {
		f.t.Errorf("%s %s answers with a token: %s", method, target, rr.Body.String())
	}
	return rr.Code, rr.Body.String()
}

// want sends a request and checks its status and that the body holds contains.
func (f *consoleFixture) want(tenant, method, target, body string, status int, contains string) string {
	f.t.Helper()
	code, got := f.do(tenant, method, target, body)
	if code != status || !strings.Contains(got, contains) {
		f.t.Errorf("%s %s %s = %d %s, want %d containing %q", method, target, body, code, got, status, contains)
	}
	return got
}

const newTeamSkills = `{"slug":"team-skills","origin":"internal","owner":"acme","repo":"skills","integration":"acme"}`

func TestMarketplaceAPI_CreateServesWithoutARestart(t *testing.T) {
	f := newConsoleFixture(t)
	f.want("example", http.MethodPost, "/marketplaces", newTeamSkills, http.StatusCreated, `"source":"api"`)
	f.want("example", http.MethodGet, "/marketplaces", "", http.StatusOK, `"slug":"team-skills"`)
	f.want("example", http.MethodGet, "/marketplaces/skills?marketplace=team-skills", "", http.StatusOK, `"path":"skills/pdf"`)
	f.want("example", http.MethodPost, "/bundles",
		`{"slug":"review","name":"Review","skills":[{"marketplace":"team-skills","path":"skills/pdf"}]}`, http.StatusCreated, `"slug":"review"`)
	// Every token was for the one repository, read only.
	for _, c := range f.minter.calls {
		if c != (mintCall{tenant: "example", connection: "acme", repo: "acme/skills", permissions: "contents:read"}) {
			t.Errorf("mint %+v", c)
		}
	}
	// The declared Marketplace is still there, managed in git.
	f.want("example", http.MethodGet, "/marketplaces", "", http.StatusOK, `"source":"declared"`)
}

func TestMarketplaceAPI_Refusals(t *testing.T) {
	body := func(slug, repo, integration string) string {
		return `{"slug":"` + slug + `","origin":"internal","owner":"example-org","repo":"` + repo + `","integration":"` + integration + `"}`
	}
	for _, tc := range []struct {
		name, body string
		setup      func(*consoleFixture)
		status     int
		code       string
	}{
		{name: "invalid slug", body: body("Team", "skills", "acme"), status: 400, code: codeInvalidRequest},
		{name: "reserved slug", body: body("bundles", "skills", "acme"), status: 400, code: codeInvalidRequest},
		{name: "path in the repository", body: body("s", "..", "acme"), status: 400, code: codeInvalidRequest},
		{name: "ref with a space", body: `{"slug":"s","origin":"internal","owner":"a","repo":"b","ref":"a b","integration":"acme"}`, status: 400, code: codeInvalidRequest},
		{name: "declared slug", body: body("declared", "skills", "acme"), status: 409, code: api.ErrCodeResourceExists},
		{name: "declared repository", body: body("s", "Declared", "acme"), status: 409, code: api.ErrCodeResourceExists},
		{name: "another tenant's integration", body: body("s", "skills", "theirs"), status: 400, code: codeInvalidRequest},
		{name: "not a GitHub integration", body: body("s", "skills", "chat"), status: 400, code: codeInvalidRequest},
		{name: "integration of another GitHub API", body: body("s", "skills", "ghes"), status: 400, code: codeInvalidRequest},
		{name: "without the write scope", body: body("s", "skills", "acme"), status: 403, code: "forbidden",
			setup: func(f *consoleFixture) { f.eval.denied = map[string]bool{"marketplaces": true} }},
		{name: "without the integration's scope", body: body("s", "skills", "acme"), status: 403, code: api.ErrCodeForbidden,
			setup: func(f *consoleFixture) { f.eval.denied = map[string]bool{"acme:contents": true} }},
		{name: "API authoring disabled", body: body("s", "skills", "acme"), status: 403, code: api.ErrCodeAPIAuthoringDisabled,
			setup: func(f *consoleFixture) { f.locked["example"] = true }},
		{name: "missing ref or unreadable repository", body: body("s", "skills", "acme"), status: 400, code: codeRepositoryUnreadable,
			setup: func(f *consoleFixture) { f.github.refErr = ghclient.ErrNotFound }},
		{name: "integration that cannot mint", body: body("s", "skills", "acme"), status: 400, code: codeRepositoryUnreadable,
			setup: func(f *consoleFixture) {
				f.minter.errs = map[string]error{"contents:read": egressgateway.ErrRefused, "metadata:read": egressgateway.ErrRefused}
			}},
		{name: "egress gateway down", body: body("s", "skills", "acme"), status: 502, code: codeMarketplaceUnavailable,
			setup: func(f *consoleFixture) {
				f.minter.errs = map[string]error{"contents:read": egressgateway.ErrUnavailable}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newConsoleFixture(t)
			if tc.setup != nil {
				tc.setup(f)
			}
			f.want("example", http.MethodPost, "/marketplaces", tc.body, tc.status, `"`+tc.code+`"`)
			if len(f.store.rows) != 0 {
				t.Errorf("stored %+v", f.store.rows)
			}
		})
	}
}

// A repository outside the installation is read with metadata alone.
func TestMarketplaceAPI_PublicRepositoryOutsideTheInstallation(t *testing.T) {
	f := newConsoleFixture(t)
	f.minter.errs = map[string]error{"contents:read": egressgateway.ErrRefused}
	f.want("example", http.MethodPost, "/marketplaces", newTeamSkills, http.StatusCreated, `"team-skills"`)
	last := f.minter.calls[len(f.minter.calls)-1]
	if last.repo != "" || last.permissions != "metadata:read" {
		t.Errorf("fallback mint = %+v", last)
	}
}

func TestMarketplaceAPI_UpdateAndDelete(t *testing.T) {
	f := newConsoleFixture(t)
	f.want("example", http.MethodPost, "/marketplaces", newTeamSkills, http.StatusCreated, "")
	f.want("example", http.MethodPost, "/marketplaces", strings.Replace(newTeamSkills, "team-skills", "again", 1), http.StatusConflict, api.ErrCodeResourceExists)
	f.want("example", http.MethodPatch, "/marketplaces/team-skills", `{"ref":"release"}`, http.StatusOK, `"ref":"release"`)
	f.want("example", http.MethodPatch, "/marketplaces/team-skills", `{"repo":"declared","owner":"example-org"}`, http.StatusConflict, api.ErrCodeResourceExists)

	f.want("example", http.MethodPost, "/bundles",
		`{"slug":"review","name":"Code review","skills":[{"marketplace":"team-skills","path":"skills/pdf"}]}`, http.StatusCreated, "")
	got := f.want("example", http.MethodDelete, "/marketplaces/team-skills", "", http.StatusConflict, codeMarketplaceInUse)
	if !strings.Contains(got, `"name":"Code review"`) {
		t.Errorf("delete in use does not name the bundle: %s", got)
	}
	f.want("example", http.MethodDelete, "/marketplaces/team-skills?confirm=true", "", http.StatusNoContent, "")
	if _, ok := f.registry.Find("example", "team-skills"); ok {
		t.Error("a deleted Marketplace is still served")
	}
}

func TestMarketplaceAPI_DeclaredIsReadOnly(t *testing.T) {
	f := newConsoleFixture(t)
	f.want("example", http.MethodPatch, "/marketplaces/declared", `{"ref":"x"}`, http.StatusConflict, api.ErrCodeManagedByResource)
	f.want("example", http.MethodDelete, "/marketplaces/declared?confirm=true", "", http.StatusConflict, api.ErrCodeManagedByResource)
}

func TestMarketplaceAPI_TenantIsolation(t *testing.T) {
	f := newConsoleFixture(t)
	f.want("example", http.MethodPost, "/marketplaces", newTeamSkills, http.StatusCreated, "")
	f.want("other", http.MethodGet, "/marketplaces", "", http.StatusOK, `"marketplaces":[]`)
	f.want("other", http.MethodPatch, "/marketplaces/team-skills", `{"ref":"x"}`, http.StatusNotFound, codeNotFound)
	f.want("other", http.MethodDelete, "/marketplaces/team-skills", "", http.StatusNotFound, codeNotFound)
	f.want("other", http.MethodPost, "/marketplaces", newTeamSkills, http.StatusBadRequest, codeInvalidRequest)
}

// A declared Marketplace that takes a console one's slug or repository wins.
func TestRegistry_DeclaredWinsOverConsole(t *testing.T) {
	f := newConsoleFixture(t)
	f.store.rows = []ConsoleMarketplace{
		{TenantID: "example", Slug: "declared", Origin: originInternal, Owner: "acme", Repo: "a", Integration: "acme"},
		{TenantID: "example", Slug: "same-repo", Origin: originInternal, Owner: "Example-Org", Repo: "Declared", Integration: "acme"},
		{TenantID: "example", Slug: "orphan", Origin: originInternal, Owner: "acme", Repo: "b", Integration: "removed"},
	}
	if err := f.registry.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	var served []string
	for _, m := range f.registry.All() {
		served = append(served, m.Slug+" "+m.Repository())
	}
	if want := []string{"declared example-org/declared", "orphan acme/b"}; !slices.Equal(served, want) {
		t.Errorf("served = %v, want %v", served, want)
	}
	if got := f.want("example", http.MethodGet, "/marketplaces", "", http.StatusOK, `"conflict"`); strings.Count(got, `"conflict"`) != 2 {
		t.Errorf("list = %s, want both shadowed with their conflict", got)
	}
	// Without its integration a Marketplace fails closed.
	f.want("example", http.MethodGet, "/marketplaces/skills?marketplace=orphan", "", http.StatusBadGateway, codeMarketplaceUnavailable)
	// The shadowed one can still be removed.
	f.want("example", http.MethodDelete, "/marketplaces/declared", "", http.StatusNoContent, "")
}

func TestIntegrationTokens_OutageIsTransient(t *testing.T) {
	p := &integrationTokens{minter: &fakeRepoMinter{errs: map[string]error{"contents:read": egressgateway.ErrUnavailable}}, now: time.Now}
	if _, err := p.Token(context.Background()); !errors.Is(err, ghclient.ErrUnavailable) {
		t.Errorf("err = %v, want a transient failure", err)
	}
}

func TestIntegrationTokens_RefusalFailsClosed(t *testing.T) {
	// The gateway's 403 for a refused App.
	p := &integrationTokens{minter: &fakeRepoMinter{errs: map[string]error{"contents:read": egressgateway.ErrUnexpectedStatus}}, now: time.Now}
	if _, err := p.Token(context.Background()); !errors.Is(err, ErrCredentialUnavailable) || errors.Is(err, ghclient.ErrUnavailable) {
		t.Errorf("err = %v, want ErrCredentialUnavailable and not transient", err)
	}
}
