package integrations_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	atlassianclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/atlassian"
	gitlabclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/gitlab"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	planeclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/plane"
	slackclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/slack"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/atlassian"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/gitlab"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/plane"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/slack"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const cloudID = "0b6c1a52-7f0e-4c0b-9a55-0c0a4f1f2a11"

// answer is what the stand-in says to one path. A path it has none for is a 404.
type answer struct {
	status  int
	body    string
	headers map[string]string
	delay   time.Duration
}

// toStandIn sends every call to the stand-in, whatever host it names.
type toStandIn struct{ host string }

func (t toStandIn) RoundTrip(r *http.Request) (*http.Response, error) {
	c := r.Clone(r.Context())
	c.URL.Scheme, c.URL.Host, c.Host = "http", t.host, t.host
	return http.DefaultTransport.RoundTrip(c)
}

func standIn(t *testing.T, answers map[string]answer) *httpclient.Base {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, ok := answers[r.URL.EscapedPath()]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		select {
		case <-time.After(a.delay):
		case <-r.Context().Done():
			return
		}
		for k, v := range a.headers {
			w.Header().Set(k, v)
		}
		if a.status != 0 {
			w.WriteHeader(a.status)
		}
		_, _ = io.WriteString(w, a.body)
	}))
	t.Cleanup(server.Close)
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return httpclient.NewWithTransport("test", logging.NewLogger(), 300*time.Millisecond, toStandIn{u.Host}, nil)
}

// loopbackGuard reaches the test servers.
func loopbackGuard() *httpclient.EndpointGuard {
	return &httpclient.EndpointGuard{Check: func(netip.Addr) error { return nil }}
}

var connectors = map[string]func(*httpclient.Base) integrations.ConsoleConnector{
	slack.Provider: func(b *httpclient.Base) integrations.ConsoleConnector {
		return slack.NewConnector(slackclient.NewClientWith(b))
	},
	gitlab.Provider: func(b *httpclient.Base) integrations.ConsoleConnector {
		return gitlab.NewConnector(gitlabclient.NewClientWith(b))
	},
	plane.Provider: func(b *httpclient.Base) integrations.ConsoleConnector {
		return plane.NewConnector(planeclient.NewClientWith(b))
	},
	atlassian.Provider: func(b *httpclient.Base) integrations.ConsoleConnector {
		return atlassian.NewConnector(atlassianclient.NewClientWith(b))
	},
}

func slackAnswer(scopes string) map[string]answer {
	return map[string]answer{"/api/auth.test": {
		body:    `{"ok":true,"team_id":"T04E8R1LP","team":"Engineering","bot_id":"B1"}`,
		headers: map[string]string{"X-OAuth-Scopes": scopes},
	}}
}

func gitlabAnswers(scopes, expires, path string) map[string]answer {
	return map[string]answer{
		"/api/v4/personal_access_tokens/self": {body: `{"active":true,"scopes":[` + scopes + `],"expires_at":"` + expires + `"}`},
		"/api/v4/groups/acme%2Fplatform":      {body: `{"full_path":"` + path + `"}`},
	}
}

func atlassianAnswers(projects, myself int) map[string]answer {
	return map[string]answer{
		"/_edge/tenant_info": {body: `{"cloudId":"` + cloudID + `"}`},
		"/ex/jira/" + cloudID + "/rest/api/3/project/search": {status: projects, body: `{}`},
		"/ex/jira/" + cloudID + "/rest/api/3/myself":         {status: myself, body: `{}`},
	}
}

const (
	members = "/api/v1/workspaces/acme/members/"
	allBot  = "app_mentions:read,chat:write,im:history,channels:history,channels:read,groups:history,groups:read,im:read," +
		"mpim:history,mpim:read,reactions:write,users:read,users:read.email"
	allGitLab = `"api","read_repository","write_repository","mcp"`
)

func TestCheckConsole(t *testing.T) {
	warned := func(scopes ...string) []integrations.CheckWarning {
		return []integrations.CheckWarning{{Code: integrations.ReasonMissingScope, Field: integrations.FieldToken, Scopes: scopes}}
	}
	refused := func(field, reason string, scopes ...string) *integrations.CheckError {
		return &integrations.CheckError{Field: field, Reason: reason, Scopes: scopes}
	}
	slackIn := integrations.ConsoleInput{Token: "xoxb-1", Tools: true}
	gitlabIn := integrations.ConsoleInput{Account: "acme/platform", Token: "glpat-1", Tools: true}
	planeIn := integrations.ConsoleInput{Account: "acme", Token: "plane_api_1"}
	atlassianIn := integrations.ConsoleInput{Account: "acme.atlassian.net", Token: "ATSTT1", AccountLinking: true}
	team := integrations.ConsoleAccount{ID: "T04E8R1LP", Name: "Engineering"}
	group := integrations.ConsoleAccount{ID: "acme/platform", Name: "acme/platform"}
	site := integrations.ConsoleAccount{ID: "acme.atlassian.net", Name: "acme.atlassian.net", CloudID: cloudID}
	with := func(a integrations.ConsoleAccount, w []integrations.CheckWarning) integrations.ConsoleAccount {
		a.Warnings = w
		return a
	}

	for _, c := range []struct {
		name, provider string
		answers        map[string]answer
		in             integrations.ConsoleInput
		want           integrations.ConsoleAccount
		err            *integrations.CheckError
	}{
		{name: "slack", provider: slack.Provider, answers: slackAnswer(allBot), in: slackIn, want: team},
		{name: "slack without a tool scope", provider: slack.Provider, in: slackIn,
			answers: slackAnswer(strings.Replace(allBot, "reactions:write,", "", 1)),
			want:    with(team, warned("reactions:write"))},
		{name: "slack without a required scope", provider: slack.Provider, in: slackIn,
			answers: slackAnswer(strings.Replace(allBot, "chat:write,", "", 1)),
			err:     refused("token", "missing_scope", "chat:write")},
		{name: "slack user token", provider: slack.Provider, in: integrations.ConsoleInput{Token: "xoxp-1"},
			err: refused("token", "wrong_kind")},
		{name: "slack refuses", provider: slack.Provider, in: slackIn,
			answers: map[string]answer{"/api/auth.test": {body: `{"ok":false,"error":"invalid_auth"}`}},
			err:     refused("token", "invalid_credential")},
		{name: "slack expired", provider: slack.Provider, in: slackIn,
			answers: map[string]answer{"/api/auth.test": {body: `{"ok":false,"error":"token_expired"}`}},
			err:     refused("token", "expired")},
		{name: "slack slow", provider: slack.Provider, in: slackIn,
			answers: map[string]answer{"/api/auth.test": {delay: 2 * time.Second}},
			err:     refused("token", "timeout")},
		{name: "slack broken", provider: slack.Provider, in: slackIn,
			answers: map[string]answer{"/api/auth.test": {body: `<html>`}},
			err:     refused("token", "unreachable")},
		{name: "slack rate limit", provider: slack.Provider, in: slackIn,
			answers: map[string]answer{"/api/auth.test": {status: 429}},
			err:     refused("token", "rate_limited")},

		{name: "gitlab", provider: gitlab.Provider, answers: gitlabAnswers(allGitLab, "2999-01-01", "acme/platform"), in: gitlabIn, want: group},
		{name: "gitlab read only", provider: gitlab.Provider, answers: gitlabAnswers(`"read_api"`, "", "acme/platform"), in: gitlabIn,
			want: with(group, warned("api", "write_repository", "read_repository", "mcp"))},
		{name: "gitlab fine-grained", provider: gitlab.Provider, answers: gitlabAnswers(`"granular"`, "", "acme/platform"), in: gitlabIn, want: group},
		{name: "gitlab missing scope", provider: gitlab.Provider, answers: gitlabAnswers(`"mcp"`, "", "acme/platform"), in: gitlabIn,
			err: refused("token", "missing_scope", "api")},
		{name: "gitlab expired", provider: gitlab.Provider, answers: gitlabAnswers(allGitLab, "2020-01-01", "acme/platform"), in: gitlabIn,
			err: refused("token", "expired")},
		{name: "gitlab refuses", provider: gitlab.Provider, in: gitlabIn,
			answers: map[string]answer{"/api/v4/personal_access_tokens/self": {status: 401}},
			err:     refused("token", "invalid_credential")},
		{name: "gitlab other group", provider: gitlab.Provider, answers: gitlabAnswers(allGitLab, "", "other/group"), in: gitlabIn,
			err: refused("group", "not_found")},
		{name: "gitlab broken address", provider: gitlab.Provider,
			in:      integrations.ConsoleInput{Address: "https://git.acme.org", Account: "acme/platform", Token: "glpat-1"},
			answers: map[string]answer{"/api/v4/personal_access_tokens/self": {status: 500}},
			err:     refused("address", "unreachable")},

		{name: "plane", provider: plane.Provider, answers: map[string]answer{members: {body: `[]`}}, in: planeIn,
			want: integrations.ConsoleAccount{ID: "acme", Name: "acme"}},
		{name: "plane refuses", provider: plane.Provider, answers: map[string]answer{members: {status: 403}}, in: planeIn,
			err: refused("token", "invalid_credential")},
		{name: "plane no workspace", provider: plane.Provider, in: planeIn, err: refused("workspace", "not_found")},
		{name: "plane slow", provider: plane.Provider, answers: map[string]answer{members: {delay: 2 * time.Second}}, in: planeIn,
			err: refused("token", "timeout")},
		{name: "plane broken", provider: plane.Provider, answers: map[string]answer{members: {body: `{`}}, in: planeIn,
			err: refused("token", "unreachable")},

		{name: "atlassian", provider: atlassian.Provider, answers: atlassianAnswers(200, 200), in: atlassianIn, want: site},
		{name: "atlassian without read:jira-user", provider: atlassian.Provider, answers: atlassianAnswers(200, 403), in: atlassianIn,
			want: with(site, warned("read:jira-user"))},
		{name: "atlassian missing scope", provider: atlassian.Provider, answers: atlassianAnswers(403, 200), in: atlassianIn,
			err: refused("token", "missing_scope", "read:jira-work")},
		{name: "atlassian refuses", provider: atlassian.Provider, answers: atlassianAnswers(401, 401), in: atlassianIn,
			err: refused("token", "invalid_credential")},
		{name: "atlassian no site", provider: atlassian.Provider, in: atlassianIn, err: refused("site", "not_found")},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := connectors[c.provider](standIn(t, c.answers)).CheckConsole(t.Context(), c.in)
			var checked *integrations.CheckError
			switch {
			case c.err == nil && err != nil:
				t.Fatalf("err = %v", err)
			case c.err != nil && (!errors.As(err, &checked) || !reflect.DeepEqual(checked, c.err)):
				t.Fatalf("err = %v, want %v", err, c.err)
			case !reflect.DeepEqual(got, c.want):
				t.Errorf("account = %+v, want %+v", got, c.want)
			}
		})
	}
}

// The guarded client refuses an address the guard refuses, and never follows a
// redirect to another host, so a credential does not leave the address typed.
func TestCheckConsoleStaysOnItsAddress(t *testing.T) {
	var reached bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	t.Cleanup(other.Close)
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(first.Close)

	for name, guard := range map[string]*httpclient.EndpointGuard{"refused address": {}, "redirect": loopbackGuard()} {
		t.Run(name, func(t *testing.T) {
			client := planeclient.NewGuardedClient(logging.NewLogger(), guard)
			status, err := client.CheckWorkspace(context.Background(), first.URL, "secret", "acme")
			if got := httpclient.CheckFailure(status, err); got != integrations.ReasonAddressRefused {
				t.Errorf("reason = %q (%v), want address_refused", got, err)
			}
		})
	}
	if reached {
		t.Error("a call followed the redirect to another host")
	}
}

func TestSlackManifest(t *testing.T) {
	raw, err := slack.Manifest("Acme Platform slack-engineering-team-of-many", "https://api.x.org/api/v1/webhooks/1", "https://x.org/api/integration-links/callback")
	if err != nil {
		t.Fatal(err)
	}
	checkManifest(t, raw)
}
