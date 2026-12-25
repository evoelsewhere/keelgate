package githubapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const (
	checkedCommentToken = "ghp_the-comment-token"
	checkedInstallToken = "ghs_the-installation-token"
)

// checkSecrets holds the key and the comment token by their references.
type checkSecrets map[string][]byte

func (s checkSecrets) Resolve(_ context.Context, ref string) ([]byte, error) {
	if v, ok := s[ref]; ok {
		return v, nil
	}
	return nil, fmt.Errorf("no secret %s", ref)
}

// fakeGitHub answers the calls of a check. An empty answer is the one of a connection that works.
type fakeGitHub struct {
	installation, mint, read, user func(http.ResponseWriter)
	// clock is how far GitHub's clock is ahead of the host's.
	clock time.Duration
	calls []string
}

func says(status int, body string, header ...string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Date", time.Now().Add(f.clock).UTC().Format(http.TimeFormat))
	answer, normal := f.installation, says(200, `{"permissions":{"metadata":"read","contents":"write","issues":"read"},"suspended_at":null}`)
	switch call := r.Method + " " + r.URL.Path; call {
	case "GET /app/installations/7":
	case "POST /app/installations/7/access_tokens":
		answer, normal = f.mint, says(201, `{"token":"`+checkedInstallToken+`"}`)
	case "GET /installation/repositories":
		answer, normal = f.read, says(200, `{"total_count":1}`)
	case "GET /user":
		answer, normal = f.user, says(200, `{"login":"octo-bot"}`)
	default:
		w.WriteHeader(http.StatusTeapot)
		return
	}
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	if answer == nil {
		answer = normal
	}
	answer(w)
}

func TestCheck(t *testing.T) {
	key := testKeyPEM(t)
	inDays := func(d float64) string {
		return time.Now().Add(time.Duration(d * float64(24*time.Hour))).UTC().Format("2006-01-02 15:04:05 MST")
	}
	badCredentials := says(401, `{"message":"Bad credentials"}`)
	for _, tc := range []struct {
		name    string
		github  fakeGitHub
		secrets checkSecrets
		// want has the code of each part GitHub gave an answer about, "" for none.
		want map[platformconns.CheckPart]platformconns.CheckCode
		also func(t *testing.T, got platformconns.CheckResult)
	}{
		{name: "works", want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "", "clock": "", "comment_token": ""}},
		{name: "the App was removed", github: fakeGitHub{installation: says(404, `{"message":"Integration not found"}`)},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "app_gone", "clock": "", "comment_token": ""}},
		{name: "removed between two calls", github: fakeGitHub{mint: says(404, `{"message":"Not Found"}`)},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "app_gone", "clock": "", "comment_token": ""}},
		{name: "suspended", github: fakeGitHub{installation: says(200, `{"permissions":{},"suspended_at":"2026-12-01T00:00:00Z"}`)},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "app_suspended", "clock": "", "comment_token": ""}},
		{name: "the key was revoked", github: fakeGitHub{installation: says(401, `{"message":"A JSON web token could not be decoded"}`)},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "key_refused", "clock": "", "comment_token": ""}},
		{name: "the key is no key", secrets: checkSecrets{"key": []byte("not a key"), "comment": []byte(checkedCommentToken)},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "key_refused", "comment_token": ""}},
		{name: "a right is missing", github: fakeGitHub{installation: says(200, `{"permissions":{"metadata":"read","contents":"read"}}`)},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "right_missing", "clock": "", "comment_token": ""},
			also: func(t *testing.T, got platformconns.CheckResult) {
				if p := got.Parts["app"].Permissions; !slices.Equal(p, []string{"contents (write)", "issues (read)"}) {
					t.Errorf("missing = %v", p)
				}
			}},
		{name: "the address is not allowed", github: fakeGitHub{read: says(403, `{"message":"the organization has an IP allow list enabled"}`)},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "refused", "clock": "", "comment_token": ""},
			also: func(t *testing.T, got platformconns.CheckResult) {
				if got.Parts["app"].Status != 403 {
					t.Errorf("status = %d", got.Parts["app"].Status)
				}
			}},
		{name: "the clock is behind, so the key is not blamed", github: fakeGitHub{clock: 12 * time.Minute, installation: badCredentials},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"clock": "clock_off", "comment_token": ""},
			also: func(t *testing.T, got platformconns.CheckResult) {
				if s := got.Parts["clock"].ClockSeconds; s < -725 || s > -715 {
					t.Errorf("clock = %d seconds, want 720 behind", s)
				}
			}},
		{name: "the clock is ahead and GitHub answers still", github: fakeGitHub{clock: -90 * time.Second},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "", "clock": "clock_off", "comment_token": ""}},
		{name: "the clock is a little off", github: fakeGitHub{clock: 40 * time.Second},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "", "clock": "", "comment_token": ""}},
		{name: "the comment token ended", github: fakeGitHub{user: badCredentials},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "", "clock": "", "comment_token": "token_refused"}},
		{name: "the comment token ends in 5 days", github: fakeGitHub{user: says(200, `{}`, tokenExpiration, inDays(5.5))},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "", "clock": "", "comment_token": "token_expiring"},
			also: func(t *testing.T, got platformconns.CheckResult) {
				if at := got.Parts["comment_token"].ExpiresAt; at == nil || time.Until(*at) < 5*24*time.Hour {
					t.Errorf("expires at %v", at)
				}
			}},
		{name: "the comment token ends in 8 days", github: fakeGitHub{user: says(200, `{}`, tokenExpiration, inDays(8))},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "", "clock": "", "comment_token": ""}},
		{name: "an end nobody can read is no fault", github: fakeGitHub{user: says(200, `{}`, tokenExpiration, "soon")},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"app": "", "clock": "", "comment_token": ""}},
		{name: "GitHub is down", github: fakeGitHub{installation: says(502, `bad gateway`), user: says(503, ``)},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"clock": ""}},
		{name: "a proxy answers for GitHub", github: fakeGitHub{installation: says(200, `<html>sign in</html>`)},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"clock": "", "comment_token": ""}},
		{name: "a primary rate limit", github: fakeGitHub{read: says(403, `{}`, "X-RateLimit-Remaining", "0", "X-RateLimit-Reset", "1798000000")},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"clock": ""},
			also: func(t *testing.T, got platformconns.CheckResult) {
				if !got.RateLimited || got.RetryAt == nil || got.RetryAt.Unix() != 1798000000 {
					t.Errorf("result = %+v", got)
				}
			}},
		{name: "a secondary rate limit", github: fakeGitHub{installation: says(403, `{"message":"You have exceeded a secondary rate limit"}`)},
			want: map[platformconns.CheckPart]platformconns.CheckCode{"clock": ""},
			also: func(t *testing.T, got platformconns.CheckResult) {
				if !got.RateLimited || got.RetryAt != nil {
					t.Errorf("result = %+v", got)
				}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(&tc.github)
			defer srv.Close()
			if tc.secrets == nil {
				tc.secrets = checkSecrets{"key": key, "comment": []byte(checkedCommentToken + "\n")}
			}
			var logs bytes.Buffer
			logger := logging.NewLoggerWithOutput(&logs)
			c := open(t, New(ghclient.NewClient(srv.URL, logger), tc.secrets, logger), credentials.Connection{
				ID: "t|github", TenantID: "t", Name: "github", SecretRef: "key", CommentTokenRef: "comment",
				Config: mustConfig(t, config{AppID: "1", InstallationID: 7, Permissions: map[string]string{"contents": "write", "issues": "read"}}),
			})
			got, err := c.(credentials.Checker).Check(context.Background())
			if err != nil {
				t.Fatalf("Check: %v", err)
			}
			codes := map[platformconns.CheckPart]platformconns.CheckCode{}
			for part, fault := range got.Parts {
				codes[part] = ""
				if fault != nil {
					codes[part] = fault.Code
				}
			}
			if !maps.Equal(codes, tc.want) {
				t.Errorf("parts = %v, want %v", codes, tc.want)
			}
			if tc.also != nil && !t.Failed() {
				tc.also(t, got)
			}
			answer, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			for _, secret := range []string{checkedCommentToken, checkedInstallToken, "PRIVATE KEY", "eyJ", "Bad credentials"} {
				if strings.Contains(logs.String()+string(answer), secret) {
					t.Errorf("%q is in the log or the answer: %s %s", secret, logs.String(), answer)
				}
			}
		})
	}
}

// tokenExpiration is GitHub's header for the end of a token.
const tokenExpiration = "GitHub-Authentication-Token-Expiration"

// A check makes at most four calls, each time with a new token, and leaves none for others.
func TestCheck_UsesANewTokenAndKeepsNone(t *testing.T) {
	gh := &fakeGitHub{}
	srv := httptest.NewServer(gh)
	defer srv.Close()
	a := New(ghclient.NewClient(srv.URL, logging.NewLoggerWithOutput(&bytes.Buffer{})), checkSecrets{"key": testKeyPEM(t)}, logging.NewLoggerWithOutput(&bytes.Buffer{}))
	conn := credentials.Connection{ID: "t|github", SecretRef: "key", Config: mustConfig(t, config{AppID: "1", InstallationID: 7})}
	for range 2 {
		got, err := open(t, a, conn).(credentials.Checker).Check(context.Background())
		if err != nil || got.Parts["app"] != nil {
			t.Fatalf("Check = %+v, %v", got, err)
		}
		if fault, known := got.Parts["comment_token"]; !known || fault != nil {
			t.Errorf("a connection without a comment token has none at fault: %v, %v", fault, known)
		}
	}
	if len(gh.calls) != 6 {
		t.Errorf("calls = %v, want three for each check", gh.calls)
	}
	if len(a.cache) != 0 {
		t.Errorf("the check left %d tokens", len(a.cache))
	}
}

// A secret that cannot be read, and a check that runs out of time, say nothing about the connection.
func TestCheck_OwnFaults(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	logger := logging.NewLoggerWithOutput(&bytes.Buffer{})
	conn := credentials.Connection{ID: "t|github", SecretRef: "key", Config: mustConfig(t, config{AppID: "1", InstallationID: 7})}

	if _, err := open(t, New(ghclient.NewClient(srv.URL, logger), checkSecrets{}, logger), conn).(credentials.Checker).Check(context.Background()); err == nil {
		t.Error("a key that cannot be read must be an error")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	got, err := open(t, New(ghclient.NewClient(srv.URL, logger), checkSecrets{"key": testKeyPEM(t)}, logger), conn).(credentials.Checker).Check(ctx)
	if _, known := got.Parts["app"]; err != nil || known {
		t.Errorf("a check out of time = %+v, %v; want nothing known", got, err)
	}
}
