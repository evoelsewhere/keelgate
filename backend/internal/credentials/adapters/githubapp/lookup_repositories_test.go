package githubapp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// installationOf serves an installation that holds the repositories in held. As
// GitHub does, it answers 422 to a token request naming any other. minted
// records the repositories of each token it gave.
func installationOf(t *testing.T, held []string, minted *[][]string) *connector {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/app/installations/42":
			_ = json.NewEncoder(w).Encode(map[string]any{"permissions": map[string]string{"contents": "read", "issues": "read", "metadata": "read"}})
		case "/app/installations/42/access_tokens":
			var req ghclient.InstallationTokenRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			for _, repo := range req.Repositories {
				if !slices.Contains(held, repo) {
					w.WriteHeader(http.StatusUnprocessableEntity)
					_ = json.NewEncoder(w).Encode(map[string]string{"message": "There is at least one repository that does not exist or is not accessible to the parent installation."})
					return
				}
			}
			*minted = append(*minted, req.Repositories)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "ghs_x", "expires_at": "2999-01-01T00:00:00Z"})
		case "/installation/repositories":
			repos := []map[string]string{}
			for _, name := range held {
				repos = append(repos, map[string]string{"name": name})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"repositories": repos})
		case "/graphql":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"n0": map[string]any{"__typename": "Issue", "repository": map[string]any{"name": "widgets", "owner": map[string]any{"login": "acme"}}},
			}})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	logger := logging.NewLoggerWithOutput(io.Discard)
	a := New(ghclient.NewClient(srv.URL, logger), stubSecrets{pem: testKeyPEM(t)}, logger)
	return open(t, a, credentials.Connection{ID: "acme|github", SecretRef: "ref", Config: mustConfig(t, config{AppID: "1", InstallationID: 42, Owner: "acme"})}).(*connector)
}

// A grant can name a repository that was deleted, renamed or taken out of the
// installation. The other repositories of the grant still resolve.
func TestNodeRepositories_GrantNamesARepositoryThatIsGone(t *testing.T) {
	var minted [][]string
	c := installationOf(t, []string{"widgets", "private"}, &minted)

	for range 2 {
		got, _, err := c.NodeRepositories(t.Context(), []string{"I_1"}, []string{"issues"}, []string{"deleted", "widgets"})
		if err != nil || got["I_1"] != "acme/widgets" {
			t.Fatalf("NodeRepositories = %v, %v; want acme/widgets", got, err)
		}
	}
	// One token lists the installation, one looks up, and the second lookup uses it again.
	if len(minted) != 2 || !slices.Equal(minted[1], []string{"widgets"}) {
		t.Errorf("tokens minted for %q, want the last for widgets alone", minted)
	}
}

// With none of its repositories left, a grant must not get a token for the
// whole installation, which is what an empty list asks GitHub for.
func TestNodeRepositories_GrantNamesOnlyRepositoriesThatAreGone(t *testing.T) {
	var minted [][]string
	c := installationOf(t, []string{"private"}, &minted)

	if _, _, err := c.NodeRepositories(t.Context(), []string{"I_1"}, []string{"issues"}, []string{"deleted"}); !errors.Is(err, ghclient.ErrInstallationPermissions) {
		t.Errorf("err = %v, want ErrInstallationPermissions", err)
	}
	if len(minted) != 1 {
		t.Errorf("minted %d tokens, want only the one that lists the installation", len(minted))
	}
}
