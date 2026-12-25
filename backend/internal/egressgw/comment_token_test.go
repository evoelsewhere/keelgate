package egressgw

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/credentials/adapters/githubapp"
	"github.com/evoelsewhere/keelgate/backend/internal/credentials/adapters/passthrough"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
)

const markerCommentToken = "github_pat_marker"

// commentSecrets holds the App key and the comment token, and records what was read.
type commentSecrets struct {
	pem  []byte
	read []string
}

func (s *commentSecrets) Resolve(_ context.Context, ref string) ([]byte, error) {
	s.read = append(s.read, ref)
	if ref == "bot" {
		return []byte(markerCommentToken), nil
	}
	return s.pem, nil
}

func TestAuthorize_CommentToken(t *testing.T) {
	const repo = "https://api.github.com/repos/example-org/app"
	for _, tc := range []struct {
		name, url string
		held      []string
		wantToken bool
		forbidden bool
	}{
		{name: "comment", url: repo + "/issues/7/comments", held: []string{"issues:write"}, wantToken: true},
		{name: "comment with pulls only", url: repo + "/issues/7/comments", held: []string{"pulls:write"}, wantToken: true},
		{name: "comment without a grant", url: repo + "/issues/7/comments", held: []string{"contents:write"}, forbidden: true},
		{name: "label", url: repo + "/issues/7/labels", held: []string{"issues:write", "pulls:write"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"token":"ghs_tok","expires_at":"2099-01-01T00:00:00Z"}`)
			}))
			t.Cleanup(gh.Close)
			var log bytes.Buffer
			logger := logging.NewLoggerWithOutput(&log)
			secrets := &commentSecrets{pem: testKeyPEM(t)}
			cfg, _ := json.Marshal(map[string]any{"app_id": "1", "installation_id": 1, "owner": "example-org"})
			conns := &memConnRepo{items: map[string]*credentials.Connection{}}
			_ = conns.Create(t.Context(), &credentials.Connection{
				ID: "conn-gh", TenantID: "acme", Name: "github", Adapter: credentials.AdapterGitHubApp,
				BaseHost: "api.github.com", SecretRef: "ref", CommentTokenRef: "bot", Config: cfg,
			})
			registry := NewAdapterRegistry()
			registry.Register(githubapp.New(ghclient.NewClient(gh.URL, logger), secrets, logger))
			held := map[string]bool{}
			for _, a := range tc.held {
				held[a] = true
			}
			broker := NewBroker(grantEvaluator{held: held}, conns, registry, passthrough.New(), logger)

			u, _ := url.Parse(tc.url)
			req, _ := http.NewRequest(http.MethodPost, tc.url, nil)
			dec, err := broker.Authorize(t.Context(), claimsFor("acme", "agent:acme/reviewer", "run-1"),
				EgressRequest{Host: "api.github.com", Method: http.MethodPost, URL: u, HTTPRequest: req})
			if tc.forbidden {
				if !errors.Is(err, ErrForbidden) || len(secrets.read) != 0 {
					t.Fatalf("err = %v, secrets read = %v, want ErrForbidden and none", err, secrets.read)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if dec.Credential.CommentToken != tc.wantToken || (dec.Credential.Token == markerCommentToken) != tc.wantToken {
				t.Errorf("comment token used = %t, want %t", dec.Credential.CommentToken, tc.wantToken)
			}
			if strings.Contains(log.String(), markerCommentToken) {
				t.Error("the log holds the comment token")
			}
			if !strings.Contains(log.String(), "comment_token") {
				t.Error("the log does not say which credential was used")
			}
		})
	}
}

// An upload names its repository by id, which the App's token resolves. The
// comment token then makes the call.
func TestAuthorize_AttachmentUpload(t *testing.T) {
	const upload = "https://uploads.github.com/user-attachments/assets?name=a.png&content_type=image%2Fpng&repository_id="
	for _, tc := range []struct {
		name, id string
		held     []string
		ok       bool
	}{
		{name: "may comment there", id: "1", held: []string{"issues:write"}, ok: true},
		{name: "may only read there", id: "1", held: []string{"issues:read"}},
		{name: "another owner's repository", id: "2", held: []string{"issues:write"}},
		{name: "a repository the App does not see", id: "3", held: []string{"issues:write"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/app/installations/1":
					_, _ = io.WriteString(w, `{"permissions":{"metadata":"read","issues":"write"}}`)
				case "/app/installations/1/access_tokens":
					w.WriteHeader(http.StatusCreated)
					_, _ = io.WriteString(w, `{"token":"ghs_tok","expires_at":"2099-01-01T00:00:00Z"}`)
				case "/repositories/1":
					_, _ = io.WriteString(w, `{"name":"app","owner":{"login":"example-org"}}`)
				case "/repositories/2":
					_, _ = io.WriteString(w, `{"name":"app","owner":{"login":"contoso"}}`)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			t.Cleanup(gh.Close)
			logger := logging.NewLoggerWithOutput(io.Discard)
			secrets := &commentSecrets{pem: testKeyPEM(t)}
			cfg, _ := json.Marshal(map[string]any{"app_id": "1", "installation_id": 1, "owner": "example-org"})
			conns := &memConnRepo{items: map[string]*credentials.Connection{}}
			_ = conns.Create(t.Context(), &credentials.Connection{
				ID: "conn-gh", TenantID: "acme", Name: "github", Adapter: credentials.AdapterGitHubApp,
				BaseHost: "uploads.github.com", SecretRef: "ref", CommentTokenRef: "bot", Config: cfg,
			})
			registry := NewAdapterRegistry()
			registry.Register(githubapp.New(ghclient.NewClient(gh.URL, logger), secrets, logger))
			held := map[string]bool{}
			var scopes []string
			for _, a := range tc.held {
				held[a] = true
				scopes = append(scopes, "connection:github:"+a)
			}
			broker := NewBroker(scopedGrants{grantEvaluator{held: held}, scopes}, conns, registry, passthrough.New(), logger)

			u, _ := url.Parse(upload + tc.id)
			req, _ := http.NewRequest(http.MethodPost, u.String(), strings.NewReader("png"))
			dec, err := broker.Authorize(t.Context(), claimsFor("acme", "agent:acme/qa", "run-1"),
				EgressRequest{Host: "uploads.github.com", Method: http.MethodPost, URL: u, HTTPRequest: req})
			if !tc.ok {
				if !errors.Is(err, ErrForbidden) || slices.Contains(secrets.read, "bot") {
					t.Fatalf("err = %v, secrets read = %v, want ErrForbidden and no comment token", err, secrets.read)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if dec.Credential.Value != "token "+markerCommentToken || dec.Action != "issues:write" || dec.Qualifier != "app" {
				t.Errorf("comment token used = %t, action %s @%s, want it for issues:write @app", dec.Credential.CommentToken, dec.Action, dec.Qualifier)
			}
		})
	}
}

// scopedGrants also lists the scopes, which the broker reads to look up an id.
type scopedGrants struct {
	grantEvaluator
	scopes []string
}

func (g scopedGrants) Scopes(context.Context, policy.ScopesInput) ([]string, error) {
	return g.scopes, nil
}
