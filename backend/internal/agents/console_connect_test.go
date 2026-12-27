package agents

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	atlassianclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/atlassian"
	gitlabclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/gitlab"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	planeclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/plane"
	servicenowclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/servicenow"
	slackclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/slack"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	atlassianintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/atlassian"
	gitlabintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/gitlab"
	planeintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/plane"
	servicenowintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/servicenow"
	slackintegration "github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/slack"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const (
	markerToken         = "xoxb-Kp2tokenVn7Ds4Qx"
	markerPlainToken    = "Jr8tokenMw3Fb6Zt"
	markerNewToken      = "Lc5rotatedHq9Yg2Ne"
	markerSigningSecret = "0123456789abcdef0123456789abcdef"
	markerSigningToken  = "whsec_QW5vdGhlclNlY3JldEtleUZvclRlc3RzMTIzNDU2"
	testCloudID         = "0b6c1a52-7f0e-4c0b-9a55-0c0a4f1f2a11"
)

// providersFake stands in for Slack, GitLab, Plane and Atlassian. Every call is
// sent to it, whatever host it names.
type providersFake struct {
	mu   sync.Mutex
	host string
	// refuse answers every call with 401 and echoes the request's credentials,
	// as a careless provider would.
	refuse bool
	team   string
	group  string
	cloud  string
	scopes string
	// incidents is the status of a read of ServiceNow's incidents.
	incidents int
	calls     []string
}

func (f *providersFake) RoundTrip(r *http.Request) (*http.Response, error) {
	c := r.Clone(r.Context())
	c.Header.Set("X-Asked-Host", r.URL.Host)
	c.URL.Scheme, c.URL.Host, c.Host = "http", f.host, f.host
	return http.DefaultTransport.RoundTrip(c)
}

func (f *providersFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Header.Get("X-Asked-Host")+r.URL.Path)
	if f.refuse {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprintf(w, `{"ok":false,"error":"invalid_auth","echo":"%s %s"}`, r.Header.Get("Authorization"), r.Header.Get("X-Api-Key"))
		return
	}
	switch path := r.URL.Path; {
	case path == "/api/auth.test":
		w.Header().Set("X-Oauth-Scopes", f.scopes)
		_, _ = fmt.Fprintf(w, `{"ok":true,"team_id":%q,"team":"Engineering","bot_id":"B1"}`, f.team)
	case path == "/api/v4/personal_access_tokens/self":
		_, _ = io.WriteString(w, `{"active":true,"scopes":["api","read_repository","write_repository"]}`)
	case strings.HasPrefix(path, "/api/v4/groups/"):
		if path != "/api/v4/groups/"+f.group {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprintf(w, `{"full_path":%q}`, f.group)
	case path == "/api/v1/workspaces/acme/members/":
		_, _ = io.WriteString(w, `[]`)
	case path == "/_edge/tenant_info":
		_, _ = fmt.Fprintf(w, `{"cloudId":%q}`, f.cloud)
	case path == "/oauth_token.do" && r.Header.Get("X-Asked-Host") == "acme.service-now.com":
		if _ = r.ParseForm(); r.Form.Get("client_id") != "app-1" && r.Form.Get("client_id") != "app-2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"access","expires_in":1799}`)
	case path == "/api/now/table/incident":
		w.WriteHeader(f.incidents)
		_, _ = io.WriteString(w, `{"result":[]}`)
	case strings.HasPrefix(path, "/ex/jira/"):
		_, _ = io.WriteString(w, `{}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// connectHarness is the console harness with the checks pointed at one stand-in.
func connectHarness(t *testing.T) (*consoleHarness, *providersFake) {
	t.Helper()
	h := newConsoleHarness(t, &memConsoleStore{}, "t1")
	f := &providersFake{team: "T04E8R1LP", group: "acme/platform", cloud: testCloudID, scopes: strings.Join(slackintegration.ManifestScopes(), ","), incidents: http.StatusOK}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	f.host = u.Host
	logger := logging.NewLoggerWithOutput(h.log)
	base := httpclient.NewWithTransport("console-test", logger, 5*time.Second, f, nil)
	h.authoring.WithConnectors(map[string]integrations.ConsoleConnector{
		slackintegration.Provider:      slackintegration.NewConnector(slackclient.NewClientWith(base)),
		gitlabintegration.Provider:     gitlabintegration.NewConnector(gitlabclient.NewClientWith(base)),
		planeintegration.Provider:      planeintegration.NewConnector(planeclient.NewClientWith(base)),
		atlassianintegration.Provider:  atlassianintegration.NewConnector(atlassianclient.NewClientWith(base)),
		servicenowintegration.Provider: servicenowintegration.NewConnector(servicenowclient.NewClientWith(base, nil)),
	})
	return h, f
}

func toJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

// providerForms of a good finish, and the spec each becomes. The spec is what a
// file declares, so that the projection of both is the same.
var goodForms = []struct {
	provider, account, spec string
	form                    map[string]any
}{
	{
		provider: "slack", account: "T04E8R1LP",
		form: map[string]any{"token": markerToken, "webhook_secret": markerSigningSecret},
		spec: `{"provider":"slack","displayName":"Engineering","slack":{"teamId":"T04E8R1LP",` +
			`"signingSecretRef":{"name":"console","key":"webhook-secret"},"botTokenRef":{"name":"console","key":"token"}},"endpoints":{}}`,
	},
	{
		provider: "gitlab", account: "acme/platform",
		form: map[string]any{"group": "acme/platform", "token": markerPlainToken, "webhook_secret": markerSigningToken},
		spec: `{"provider":"gitlab","displayName":"acme/platform","gitlab":{"group":"acme/platform",` +
			`"tokenRef":{"name":"console","key":"token"},"webhookSecretRef":{"name":"console","key":"webhook-secret"}},"endpoints":{}}`,
	},
	{
		provider: "plane", account: "acme",
		form: map[string]any{"workspace": "acme", "token": markerPlainToken, "webhook_secret": markerWebhookSecret},
		spec: `{"provider":"plane","displayName":"acme","plane":{"workspaceSlug":"acme",` +
			`"apiTokenRef":{"name":"console","key":"token"},"webhookSecretRef":{"name":"console","key":"webhook-secret"}},"endpoints":{}}`,
	},
	{
		provider: "atlassian", account: "acme.atlassian.net",
		form: map[string]any{"site": "https://Acme.atlassian.net/", "token": markerPlainToken, "webhook_secret": markerWebhookSecret},
		spec: `{"provider":"atlassian","displayName":"acme.atlassian.net","atlassian":{"site":"acme.atlassian.net","cloudId":"` + testCloudID + `",` +
			`"apiKeyRef":{"name":"console","key":"token"},"webhookSecretRef":{"name":"console","key":"webhook-secret"}},"endpoints":{}}`,
	},
}

func (h *consoleHarness) startProvider(provider, name string) httpAnswer {
	h.t.Helper()
	return h.want(h.call("POST", base+"/"+provider+"/setups", `{"name":"`+name+`"}`), 201, "")
}

func (h *consoleHarness) finishProvider(provider, id string, form map[string]any) httpAnswer {
	h.t.Helper()
	return h.call("POST", base+"/"+provider+"/setups/"+id+"/finish", toJSON(form))
}

func TestConnectProviders(t *testing.T) {
	for _, c := range goodForms {
		t.Run(c.provider, func(t *testing.T) {
			h, _ := connectHarness(t)
			started := h.startProvider(c.provider, "mine")
			id := started.str("id")
			if started.str("webhook_url") != "https://api.keelgate.example.com/api/v1/webhooks/"+id ||
				started.str("callback_url") != "https://keelgate.example.com/api/integration-links/callback" {
				t.Errorf("start = %s", started.raw)
			}
			if slack := c.provider == "slack"; slack != strings.HasPrefix(started.str("create_url"), "https://api.slack.com/apps?") ||
				slack != strings.Contains(started.str("manifest"), "api/v1/webhooks/"+id) {
				t.Errorf("manifest of %s = %s", c.provider, started.raw)
			}
			listed := h.want(h.call("GET", base+"/setups", ""), 200, "")
			if !strings.Contains(listed.raw, `"provider":"`+c.provider+`"`) || !strings.Contains(listed.raw, "api/v1/webhooks/"+id) {
				t.Errorf("setups = %s", listed.raw)
			}
			if other := h.callAs("t1", "bob", "GET", base+"/setups", ""); strings.Contains(other.raw, id) {
				t.Errorf("another person sees the setup: %s", other.raw)
			}

			got := h.want(h.finishProvider(c.provider, id, c.form), 200, "")
			if got.str("status") != "connected" {
				t.Fatalf("finish = %s", got.raw)
			}
			store := h.store.(*memConsoleStore)
			row, err := store.GetIntegration(t.Context(), "t1", "mine")
			if err != nil {
				t.Fatal(err)
			}
			if row.ID != id || string(row.Spec) != c.spec {
				t.Errorf("row %s spec = %s\nwant %s", row.ID, row.Spec, c.spec)
			}
			item := h.want(h.call("GET", base+"/mine", ""), 200, "")
			console, _ := item.body["console"].(map[string]any)
			if item.str("state") != integrationConnecting || item.str("webhook_path") != "/api/v1/webhooks/"+id ||
				item.str("mcp_server") != "mine" || console["account"] != c.account || console["settings_url"] == "" {
				t.Errorf("item = %s", item.raw)
			}
			// A second finish answers with what exists, without asking the provider.
			again := h.want(h.finishProvider(c.provider, id, map[string]any{}), 200, "")
			if again.str("status") != "connected" || len(store.events) != 1 {
				t.Errorf("second finish = %s, events %v", again.raw, store.events)
			}
			if rest := h.want(h.call("GET", base+"/setups", ""), 200, ""); strings.Contains(rest.raw, id) {
				t.Errorf("the setup is still listed: %s", rest.raw)
			}
		})
	}
}

// wantCheck expects a refused value of the form.
func (h *consoleHarness) wantCheck(a httpAnswer, status int, field, reason string) {
	h.t.Helper()
	h.want(a, status, errCodeCheckFailed)
	details, _ := a.body["details"].(map[string]any)
	if details["field"] != field || details["reason"] != reason {
		h.t.Errorf("answered %s, want %s %s", a.raw, field, reason)
	}
}

func TestConnectRefusals(t *testing.T) {
	h, f := connectHarness(t)
	store := h.store.(*memConsoleStore)
	ids := map[string]string{}
	for _, c := range goodForms {
		ids[c.provider] = h.startProvider(c.provider, c.provider).str("id")
	}

	for _, c := range []struct {
		provider, set, field, reason string
		value                        any
	}{
		{provider: "slack", set: "token", value: "", field: "token", reason: "malformed"},
		{provider: "slack", set: "token", value: "xoxp-user", field: "token", reason: "wrong_kind"},
		{provider: "slack", set: "webhook_secret", value: "short", field: "webhook_secret", reason: "malformed"},
		{provider: "slack", set: "address", value: "https://slack.acme.org", field: "address", reason: "malformed"},
		{provider: "slack", set: "client_id", value: "1.2", field: "client_secret", reason: "malformed"},
		{provider: "slack", set: "client_secret", value: markerClientSecret, field: "client_id", reason: "malformed"},
		{provider: "gitlab", set: "webhook_secret", value: markerWebhookSecret, field: "webhook_secret", reason: "malformed"},
		{provider: "gitlab", set: "group", value: "a b", field: "group", reason: "malformed"},
		{provider: "gitlab", set: "group", value: "acme/other", field: "group", reason: "not_found"},
		{provider: "gitlab", set: "address", value: "http://git.acme.org", field: "address", reason: "address_refused"},
		{provider: "gitlab", set: "address", value: "https://10.0.0.1", field: "address", reason: "address_refused"},
		{provider: "gitlab", set: "address", value: "https://git.acme.org/gitlab", field: "address", reason: "malformed"},
		{provider: "plane", set: "workspace", value: "A B", field: "workspace", reason: "malformed"},
		{provider: "plane", set: "workspace", value: "nobody", field: "workspace", reason: "not_found"},
		{provider: "atlassian", set: "site", value: "not a host", field: "site", reason: "malformed"},
	} {
		var form map[string]any
		for _, g := range goodForms {
			if g.provider == c.provider {
				form = map[string]any{}
				maps.Copy(form, g.form)
			}
		}
		form[c.set] = c.value
		status := 400
		h.wantCheck(h.finishProvider(c.provider, ids[c.provider], form), status, c.field, c.reason)
	}

	f.refuse = true
	h.wantCheck(h.finishProvider("slack", ids["slack"], goodForms[0].form), 400, "token", "invalid_credential")
	f.refuse = false
	f.scopes = "chat:write"
	got := h.finishProvider("slack", ids["slack"], goodForms[0].form)
	h.wantCheck(got, 400, "token", "missing_scope")
	if !strings.Contains(got.raw, `"scopes":["app_mentions:read","im:history"]`) {
		t.Errorf("answered %s", got.raw)
	}

	// Another person, another provider and an unknown one are all one answer.
	h.want(h.callAs("t1", "bob", "POST", base+"/slack/setups/"+ids["slack"]+"/finish", toJSON(goodForms[0].form)), 404, "resource_not_found")
	h.want(h.finishProvider("gitlab", ids["slack"], goodForms[1].form), 404, "resource_not_found")
	h.want(h.callAs("t2", "ann", "POST", base+"/slack/setups/"+ids["slack"]+"/finish", toJSON(goodForms[0].form)), 404, "resource_not_found")
	h.want(h.call("POST", base+"/jira/setups", `{"name":"x"}`), 404, "resource_not_found")
	h.want(h.call("POST", base+"/slack/setups", `{"name":"gitlab"}`), 409, "conflict")
	if len(store.resources) != 0 || len(store.setups) != len(goodForms) {
		t.Errorf("rows = %d, setups = %d", len(store.resources), len(store.setups))
	}
}

func TestConnectTakenHostAndWarnings(t *testing.T) {
	h, f := connectHarness(t)
	f.scopes = strings.Replace(f.scopes, "reactions:write", "x", 1)
	id := h.startProvider("slack", "chat").str("id")
	got := h.want(h.finishProvider("slack", id, goodForms[0].form), 200, "")
	if !strings.Contains(got.raw, `"warnings":[{"code":"missing_scope","field":"token","scopes":["reactions:write"]}]`) {
		t.Errorf("finish = %s", got.raw)
	}
	if item := h.want(h.call("GET", base+"/chat", ""), 200, ""); !strings.Contains(item.raw, `"reactions:write"`) {
		t.Errorf("item = %s", item.raw)
	}

	// A second GitLab group on gitlab.com is a second connection to one host.
	gitlab := goodForms[1].form
	h.want(h.finishProvider("gitlab", h.startProvider("gitlab", "first").str("id"), gitlab), 200, "")
	h.want(h.finishProvider("gitlab", h.startProvider("gitlab", "second").str("id"), gitlab), 409, "conflict")

	// So is a declared connection to the host.
	h.write("connections.json", `[{"tenant_id":"t1","name":"declared","adapter":"apikey","base_host":"api.plane.so"}]`)
	h.want(h.finishProvider("plane", h.startProvider("plane", "work").str("id"), goodForms[2].form), 409, "conflict")
}

func TestChangeProviderIntegration(t *testing.T) {
	h, f := connectHarness(t)
	h.want(h.finishProvider("gitlab", h.startProvider("gitlab", "code").str("id"), goodForms[1].form), 200, "")
	store := h.store.(*memConsoleStore)
	path := base + "/code/credentials"
	before, _ := store.GetIntegration(t.Context(), "t1", "code")

	h.wantCheck(h.call("PUT", base+"/code", `{"version":1,"display_name":"","tools":true,"feedback":true,"account_linking":true}`),
		400, "client_id", "malformed")
	h.want(h.call("PUT", path, `{"version":1,"private_key":"k"}`), 400, "validation_failed")
	h.want(h.call("PUT", path, `{"version":1}`), 400, "validation_failed")
	h.wantCheck(h.call("PUT", path, `{"version":1,"webhook_secret":"nope"}`), 400, "webhook_secret", "malformed")
	h.want(h.call("PUT", path, `{"version":9,"token":"t"}`), 409, "conflict")
	f.group = "acme/other"
	h.wantCheck(h.call("PUT", path, `{"version":1,"token":"`+markerNewToken+`"}`), 400, "token", "different_account")
	f.group = "acme/platform"

	h.want(h.call("PUT", path, `{"version":1,"token":"`+markerNewToken+`","client_id":"app-1","client_secret":"`+markerClientSecret+`"}`), 200, "")
	after, _ := store.GetIntegration(t.Context(), "t1", "code")
	if after.Sealed[fieldToken] == before.Sealed[fieldToken] || after.Sealed[fieldClientSecret] == "" ||
		!strings.Contains(string(after.Spec), `"accountLinking":{"clientId":"app-1"`) {
		t.Errorf("after = %s", after.Spec)
	}
	// Linking turns off and on again with the client that is kept.
	for _, on := range []string{"false", "true"} {
		row, _ := store.GetIntegration(t.Context(), "t1", "code")
		h.want(h.call("PUT", base+"/code", fmt.Sprintf(
			`{"version":%d,"display_name":"Code","tools":false,"feedback":false,"account_linking":%s}`, row.Version, on)), 200, "")
	}
	h.want(h.call("DELETE", base+"/code", ""), 204, "")

	id := h.startProvider("slack", "chat").str("id")
	h.want(h.finishProvider("slack", id, goodForms[0].form), 200, "")
	f.team = "T0OTHER"
	h.wantCheck(h.call("PUT", base+"/chat/credentials", `{"version":1,"token":"`+markerToken+`"}`), 400, "token", "different_account")
}

// Every provider's integration lives its whole life, with a provider that
// echoes the credentials in its refusals.
func TestConnectNeverShowsACredential(t *testing.T) {
	spans := spanRecorder()
	seen, rows := "", ""
	secrets := []string{markerToken, markerPlainToken, markerNewToken, markerSigningSecret, markerSigningToken, markerWebhookSecret, markerClientSecret}
	for _, c := range goodForms {
		h, f := connectHarness(t)
		id := h.startProvider(c.provider, "flow").str("id")
		form := map[string]any{"client_id": "app-1", "client_secret": markerClientSecret}
		maps.Copy(form, c.form)
		f.refuse = true
		h.wantCheck(h.finishProvider(c.provider, id, form), map[bool]int{true: 502, false: 400}[c.provider == "atlassian"], map[bool]string{true: "site", false: "token"}[c.provider == "atlassian"],
			map[bool]string{true: "unreachable", false: "invalid_credential"}[c.provider == "atlassian"])
		f.refuse = false
		h.want(h.call("GET", base+"/setups", ""), 200, "")
		h.want(h.finishProvider(c.provider, id, form), 200, "")
		h.want(h.finishProvider(c.provider, id, form), 200, "")
		h.want(h.call("GET", base, ""), 200, "")
		h.want(h.call("GET", base+"/flow", ""), 200, "")
		f.refuse = true
		h.want(h.call("PUT", base+"/flow/credentials", `{"version":1,"token":"`+markerNewToken+`"}`), map[bool]int{true: 502, false: 400}[c.provider == "atlassian"], "")
		f.refuse = false
		h.want(h.call("PUT", base+"/flow/credentials", `{"version":1,"token":"`+form["token"].(string)+`"}`), 200, "")
		rows += h.store.(*memConsoleStore).dump()
		h.want(h.call("DELETE", base+"/flow", ""), 204, "")
		seen += h.responses.String() + h.log.String()
	}
	for _, s := range spans.Ended() {
		seen += fmt.Sprint(s.Name(), s.Status().Description, s.Attributes())
		for _, e := range s.Events() {
			seen += fmt.Sprint(e.Name, e.Attributes)
		}
	}
	for _, secret := range secrets {
		for where, text := range map[string]string{"a response, log or span": seen, "a row or event": rows} {
			if strings.Contains(text, secret) {
				t.Errorf("%s holds %q", where, secret)
			}
		}
	}
}

// ServiceNow signs in with an OAuth client: the client is no account linking,
// there are no events, and the secret is the token.
func TestConnectServiceNow(t *testing.T) {
	h, f := connectHarness(t)
	id := h.startProvider("servicenow", "desk").str("id")
	form := func(set, value string) map[string]any {
		out := map[string]any{"site": "https://Acme.service-now.com/", "client_id": "app-1", "token": markerPlainToken}
		if set != "" {
			out[set] = value
		}
		return out
	}
	for _, c := range []struct{ set, value, field, reason string }{
		{"site", "acme", "site", "malformed"},
		{"site", "identity.internal", "site", "malformed"},
		{"site", "other.service-now.com", "site", "not_found"},
		{"client_id", "", "client_id", "malformed"},
		{"client_id", "app-9", "token", "invalid_credential"},
		{"token", "", "token", "malformed"},
	} {
		h.wantCheck(h.finishProvider("servicenow", id, form(c.set, c.value)), 400, c.field, c.reason)
	}

	f.incidents = http.StatusForbidden
	got := h.want(h.finishProvider("servicenow", id, form("", "")), 200, "")
	if !strings.Contains(got.raw, `"scopes":["read access to incidents"]`) {
		t.Errorf("finish = %s", got.raw)
	}
	f.incidents = http.StatusOK
	store := h.store.(*memConsoleStore)
	row, _ := store.GetIntegration(t.Context(), "t1", "desk")
	want := `{"provider":"servicenow","displayName":"acme.service-now.com","servicenow":{"instance":"acme.service-now.com",` +
		`"clientId":"app-1","clientSecretRef":{"name":"console","key":"token"}},"endpoints":{}}`
	if string(row.Spec) != want || len(row.Sealed) != 1 || row.Sealed[fieldToken] == "" {
		t.Errorf("spec = %s\nwant %s, sealed %d", row.Spec, want, len(row.Sealed))
	}
	item := h.want(h.call("GET", base+"/desk", ""), 200, "")
	if item.str("mcp_server") != "desk" || item.str("trigger_source") != "" || item.str("connection") != "" || item.str("webhook_path") != "" {
		t.Errorf("item = %s", item.raw)
	}

	path := base + "/desk/credentials"
	h.want(h.call("PUT", base+"/desk", `{"version":1,"display_name":"","tools":true,"feedback":true,"account_linking":true}`), 400, "validation_failed")
	h.want(h.call("PUT", path, `{"version":1,"webhook_secret":"`+markerWebhookSecret+`"}`), 400, "validation_failed")
	h.wantCheck(h.call("PUT", path, `{"version":1,"client_id":"app-9","token":"`+markerNewToken+`"}`), 400, "token", "invalid_credential")
	h.want(h.call("PUT", path, `{"version":1,"client_id":"app-2","token":"`+markerNewToken+`"}`), 200, "")
	after, _ := store.GetIntegration(t.Context(), "t1", "desk")
	if after.Sealed[fieldToken] == row.Sealed[fieldToken] || string(after.Spec) != strings.Replace(want, "app-1", "app-2", 1) || len(after.Details.Warnings) != 0 {
		t.Errorf("after = %s, %+v", after.Spec, after.Details)
	}
	seen := h.responses.String() + h.log.String() + store.dump()
	if strings.Contains(seen, markerPlainToken) || strings.Contains(seen, markerNewToken) {
		t.Error("an answer, a log or a row holds the client secret")
	}
}
