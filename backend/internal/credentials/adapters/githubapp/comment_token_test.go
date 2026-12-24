package githubapp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const testCommentToken = "github_pat_test"

// refSecrets resolves each reference to its own value and records what was read.
type refSecrets struct {
	values map[string]string
	read   []string
}

func (s *refSecrets) Resolve(_ context.Context, ref string) ([]byte, error) {
	s.read = append(s.read, ref)
	v, ok := s.values[ref]
	if !ok {
		return nil, errors.New("no such secret")
	}
	return []byte(v), nil
}

func commentConnector(t *testing.T, secrets *refSecrets, tokenRef string, ceiling map[string]string) (credentials.Connector, *int) {
	t.Helper()
	minted := new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*minted++
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"token":"ghs_app","expires_at":"2999-01-01T00:00:00Z"}`)
	}))
	t.Cleanup(srv.Close)
	if secrets.values == nil {
		secrets.values = map[string]string{}
	}
	secrets.values["app"] = string(testKeyPEM(t))
	logger := logging.NewLoggerWithOutput(io.Discard)
	return open(t, New(ghclient.NewClient(srv.URL, logger), secrets, logger), credentials.Connection{
		ID: "c", Name: "gh", SecretRef: "app", CommentTokenRef: tokenRef,
		Config: mustConfig(t, config{AppID: "1", InstallationID: 1, Owner: "example-org", Permissions: ceiling}),
	}), minted
}

// mintFor classifies a request and mints for it, as the broker does for a caller that holds every action.
func mintFor(t *testing.T, c credentials.Connector, method, url string) (credentials.Credential, error) {
	t.Helper()
	cls, err := c.Classify(httptest.NewRequest(method, url, nil))
	if err != nil {
		t.Fatalf("Classify %s %s: %v", method, url, err)
	}
	return c.Mint(t.Context(), credentials.CallerIdentity{
		Action: cls.Action, AlsoAuthorized: cls.Alternates, Qualifier: cls.Qualifier,
		Permissions: cls.Permissions, Git: cls.Git, Comment: cls.Comment,
	})
}

const (
	repoURL    = "https://api.github.com/repos/example-org/app"
	commentURL = repoURL + "/issues/7/comments"
)

func TestMint_CommentTokenPostsNewCommentsOnly(t *testing.T) {
	appValue := basicAuth("x-access-token", "ghs_app")
	for _, tc := range []struct {
		name, method, url, tokenRef, want string
	}{
		{"new comment", "POST", commentURL, "bot", "Bearer " + testCommentToken},
		{"new comment without a token", "POST", commentURL, "", appValue},
		{"read comments", "GET", commentURL, "bot", appValue},
		{"edit a comment", "PATCH", repoURL + "/issues/comments/9", "bot", appValue},
		{"delete a comment", "DELETE", repoURL + "/issues/comments/9", "bot", appValue},
		{"add a label", "POST", repoURL + "/issues/7/labels", "bot", appValue},
		{"open an issue", "POST", repoURL + "/issues", "bot", appValue},
		{"open a pull request", "POST", repoURL + "/pulls", "bot", appValue},
		{"review a pull request", "POST", repoURL + "/pulls/7/reviews", "bot", appValue},
		{"comment on a line", "POST", repoURL + "/pulls/7/comments", "bot", appValue},
		{"react to a comment", "POST", repoURL + "/issues/comments/9/reactions", "bot", appValue},
		{"push", "POST", "https://github.com/example-org/app.git/git-receive-pack", "bot", appValue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			secrets := &refSecrets{values: map[string]string{"bot": testCommentToken + "\n"}}
			c, minted := commentConnector(t, secrets, tc.tokenRef, nil)
			// The fake answers a permission lookup with none, so the ceiling is set for the push.
			if tc.name == "push" {
				c, minted = commentConnector(t, secrets, tc.tokenRef, map[string]string{"contents": "write"})
			}
			cred, err := mintFor(t, c, tc.method, tc.url)
			if err != nil {
				t.Fatalf("Mint: %v", err)
			}
			if cred.Header != "Authorization" || cred.Value != tc.want {
				t.Errorf("credential is not the expected one (comment token used: %t)", cred.CommentToken)
			}
			usesToken := tc.want == "Bearer "+testCommentToken
			if cred.CommentToken != usesToken || (*minted == 0) != usesToken {
				t.Errorf("CommentToken = %t, App tokens minted = %d", cred.CommentToken, *minted)
			}
		})
	}
}

func TestMint_CommentTokenNeverFallsBackToTheApp(t *testing.T) {
	for name, values := range map[string]map[string]string{
		"missing": {},
		"blank":   {"bot": " \n"},
	} {
		t.Run(name, func(t *testing.T) {
			c, minted := commentConnector(t, &refSecrets{values: values}, "bot", nil)
			if _, err := mintFor(t, c, "POST", commentURL); err == nil {
				t.Fatal("Mint succeeded without a comment token")
			}
			if *minted != 0 {
				t.Error("an App token was minted in its place")
			}
		})
	}
}

func TestMint_CommentTokenKeepsTheCeiling(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ceiling map[string]string
		ok      bool
	}{
		{"issues", map[string]string{"issues": "write"}, true},
		{"pull requests", map[string]string{"pull_requests": "write"}, true},
		{"read only", map[string]string{"issues": "read", "pull_requests": "read"}, false},
		{"neither", map[string]string{"contents": "write"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			secrets := &refSecrets{values: map[string]string{"bot": testCommentToken}}
			c, _ := commentConnector(t, secrets, "bot", tc.ceiling)
			_, err := mintFor(t, c, "POST", commentURL)
			if tc.ok != (err == nil) {
				t.Fatalf("err = %v, want ok %t", err, tc.ok)
			}
			if !tc.ok && (!errors.Is(err, credentials.ErrCredentialScopeRejected) || len(secrets.read) != 0) {
				t.Errorf("err = %v, secrets read = %v", err, secrets.read)
			}
		})
	}
}
