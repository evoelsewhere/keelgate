package agents

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/egressgateway"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// fakeGitHub holds one repository, acme/shop, which is private when private is set.
type fakeGitHub struct {
	private bool
	archive []byte
	tokens  []string
}

func (f *fakeGitHub) ListRefs(_ context.Context, tok, _, repo string) (map[string]string, error) {
	f.tokens = append(f.tokens, tok)
	if repo != "shop" || (f.private && tok == "") {
		return nil, ghclient.ErrNotFound
	}
	return map[string]string{"HEAD": "s1", "refs/heads/main": "s1", "refs/tags/v1^{}": "s1"}, nil
}

func (f *fakeGitHub) GetArchive(_ context.Context, _, _, _, _ string, read func(io.Reader) error) error {
	return read(bytes.NewReader(f.archive))
}

type fakeGateway struct {
	listErr error
	names   []string
	minted  []map[string]string
}

func (f *fakeGateway) ListConnectionResources(context.Context, string, string) ([]string, error) {
	return f.names, f.listErr
}

func (f *fakeGateway) MintNarrowedToken(_ context.Context, _, _ string, permissions map[string]string) (egressgateway.Token, error) {
	f.minted = append(f.minted, permissions)
	return egressgateway.Token{Token: "installation-token"}, nil
}

type contentsPolicy struct {
	allow bool
	asked []policy.CheckInput
}

func (p *contentsPolicy) Check(_ context.Context, in policy.CheckInput) (policy.Result, error) {
	p.asked = append(p.asked, in)
	return policy.Result{Allow: p.allow}, nil
}

func repoArchive(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	content := "services: {db: {image: postgres}}"
	if err := tw.WriteHeader(&tar.Header{Name: "acme-shop-s1/compose.yaml", Typeflag: tar.TypeReg, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testSuggestions(t *testing.T, hub *fakeGitHub, gateway *fakeGateway, eval contentsChecker) *SuggestionService {
	t.Helper()
	registry := filepath.Join(t.TempDir(), "connections.json")
	body := `[{"tenant_id":"t-1","name":"github-acme","adapter":"github_app","config":{"owner":"Acme"}},
		{"tenant_id":"t-2","name":"github-other","adapter":"github_app","config":{"owner":"acme"}}]`
	if err := os.WriteFile(registry, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	hub.archive = repoArchive(t)
	logger := logging.NewLoggerWithOutput(io.Discard)
	return NewSuggestionService(newEnvironmentService(&fakeEnvStore{envs: map[string]Environment{}}, &mockRuntime{}), SuggestionSources{
		Repositories: hub, Connections: NewConnectionCatalog(registry, logger), Lister: gateway, Minter: gateway, Policy: eval,
	}, logger)
}

func personContext() context.Context {
	claims := &token.PlatformClaims{}
	claims.Keelgate.TenantID = "t-1"
	return WithCallerBearer(token.WithClaims(context.Background(), claims), "the-callers-token")
}

func TestSuggestFromPublicRepository(t *testing.T) {
	t.Parallel()
	hub, gateway := &fakeGitHub{}, &fakeGateway{}
	s := testSuggestions(t, hub, gateway, &contentsPolicy{})
	for _, req := range []SuggestionRequest{
		{Repository: "acme/shop"}, {Repository: "https://github.com/acme/shop.git", Branch: "v1"}, {Repository: "acme/shop", Branch: "main"},
	} {
		got, err := s.Suggest(personContext(), "t-1", req)
		if err != nil || len(got.Software) != 1 || got.Software[0].Name != "postgresql" || got.SandboxImage.Name != "keelgate-base" {
			t.Errorf("%+v: %+v %v", req, got, err)
		}
	}
	if len(gateway.minted) != 0 || slices.ContainsFunc(hub.tokens, func(s string) bool { return s != "" }) {
		t.Error("a token was used to read a public repository")
	}
}

func TestSuggestFromPrivateRepository(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		req     SuggestionRequest
		gateway *fakeGateway
		allow   bool
		want    error
	}{
		"allowed":                     {req: SuggestionRequest{Repository: "acme/shop", Connection: "github-acme"}, gateway: &fakeGateway{names: []string{"Shop"}}, allow: true},
		"without a connection":        {req: SuggestionRequest{Repository: "acme/shop"}, gateway: &fakeGateway{names: []string{"Shop"}}, allow: true, want: errRepositoryNotFound},
		"no read scope":               {req: SuggestionRequest{Repository: "acme/shop", Connection: "github-acme"}, gateway: &fakeGateway{listErr: egressgateway.ErrResourcesRefused}, allow: true, want: errRepositoryForbidden},
		"no contents scope":           {req: SuggestionRequest{Repository: "acme/shop", Connection: "github-acme"}, gateway: &fakeGateway{names: []string{"shop"}}, want: errRepositoryForbidden},
		"not in the installation":     {req: SuggestionRequest{Repository: "acme/shop", Connection: "github-acme"}, gateway: &fakeGateway{names: []string{"web"}}, allow: true, want: errRepositoryForbidden},
		"another owner":               {req: SuggestionRequest{Repository: "evil/shop", Connection: "github-acme"}, gateway: &fakeGateway{names: []string{"shop"}}, allow: true, want: errRepositoryForbidden},
		"another tenant's connection": {req: SuggestionRequest{Repository: "acme/shop", Connection: "github-other"}, gateway: &fakeGateway{names: []string{"shop"}}, allow: true, want: errRepositoryForbidden},
		"an unknown connection":       {req: SuggestionRequest{Repository: "acme/shop", Connection: "nope"}, gateway: &fakeGateway{names: []string{"shop"}}, allow: true, want: errRepositoryForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			hub := &fakeGitHub{private: true}
			eval := &contentsPolicy{allow: tc.allow}
			got, err := testSuggestions(t, hub, tc.gateway, eval).Suggest(personContext(), "t-1", tc.req)
			if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if tc.want != nil {
				if len(got.Software) != 0 || len(got.Files) != 0 || len(tc.gateway.minted) != 0 {
					t.Errorf("a refusal answered %+v, minted %v", got, tc.gateway.minted)
				}
				return
			}
			if len(got.Software) != 1 || len(tc.gateway.minted) != 1 || tc.gateway.minted[0]["contents"] != "read" || len(tc.gateway.minted[0]) != 1 {
				t.Errorf("%+v %v", got, tc.gateway.minted)
			}
			if in := eval.asked[0]; in.ResourceType != "connection" || in.Action != "read" || !slices.Equal(in.PathSegments, []string{"github-acme", "contents", "Shop"}) {
				t.Errorf("asked %+v", in)
			}
		})
	}
}

func TestSuggestRequests(t *testing.T) {
	t.Parallel()
	s := testSuggestions(t, &fakeGitHub{}, &fakeGateway{}, &contentsPolicy{})
	for name, req := range map[string]SuggestionRequest{
		"neither":      {},
		"both":         {Repository: "acme/shop", Files: []SuggestionFile{{Name: "go.mod"}}},
		"another host": {Repository: "https://gitlab.com/acme/shop"},
		"dot dot":      {Repository: "acme/.."},
		"folder up":    {Repository: "acme/shop", Folder: "../x"},
		"branch":       {Repository: "acme/shop", Branch: "a\x00"},
		"many files":   {Files: make([]SuggestionFile, 41)},
	} {
		if _, err := s.Suggest(personContext(), "t-1", req); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := s.Suggest(personContext(), "t-1", SuggestionRequest{Repository: "acme/shop", Branch: "nope"}); !errors.Is(err, errNoBranch) {
		t.Error(err)
	}
	got, err := s.Suggest(personContext(), "t-1", SuggestionRequest{Files: []SuggestionFile{
		{Name: `C:\code\devcontainer.json`, Content: `{"features":{"ghcr.io/devcontainers/features/rust:1":{}}}`},
	}})
	if err != nil || len(got.Software) != 1 || got.Software[0].Name != "rust" {
		t.Errorf("%+v %v", got, err)
	}
}

// The picker lists only what the caller may read, and nothing of a connection the caller may not use.
func TestSuggestionRepositories(t *testing.T) {
	t.Parallel()
	gateway := &fakeGateway{names: []string{"shop", "web"}}
	eval := &onlyRepository{name: "web"}
	s := testSuggestions(t, &fakeGitHub{}, gateway, eval)
	got, err := s.Repositories(personContext(), "t-1", "github-acme")
	if err != nil || !slices.Equal(got, []string{"acme/web"}) {
		t.Errorf("%v %v", got, err)
	}
	for _, connection := range []string{"github-other", ""} {
		if _, err := s.Repositories(personContext(), "t-1", connection); !errors.Is(err, errRepositoryForbidden) {
			t.Errorf("%q: %v", connection, err)
		}
	}
	gateway.listErr = egressgateway.ErrResourcesRefused
	if _, err = s.Repositories(personContext(), "t-1", "github-acme"); !errors.Is(err, errRepositoryForbidden) {
		t.Error(err)
	}
}

type onlyRepository struct{ name string }

func (p *onlyRepository) Check(_ context.Context, in policy.CheckInput) (policy.Result, error) {
	return policy.Result{Allow: in.PathSegments[len(in.PathSegments)-1] == p.name}, nil
}
