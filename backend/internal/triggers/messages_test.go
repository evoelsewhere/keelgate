package triggers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/egressgateway"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/messagehook"
	slackclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/slack"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

type fakeIntegrations []registeredIntegration

func (f fakeIntegrations) get(tenantID, name string) (registeredIntegration, bool) {
	i := slices.IndexFunc(f, func(e registeredIntegration) bool { return e.TenantID == tenantID && e.Name == name })
	if i < 0 {
		return registeredIntegration{}, false
	}
	return f[i], true
}

// fakeOutside is Slack, the web and the token minter. err answers the next sends, in order.
type fakeOutside struct {
	posts   []slackclient.Post
	bodies  []string
	address []string
	errs    []error
	mintErr error
}

func (f *fakeOutside) next() error {
	if len(f.errs) == 0 {
		return nil
	}
	err := f.errs[0]
	f.errs = f.errs[1:]
	return err
}

func (f *fakeOutside) MintNarrowedToken(context.Context, string, string, map[string]string) (egressgateway.Token, error) {
	return egressgateway.Token{Token: "xoxb-SECRET"}, f.mintErr
}

func (f *fakeOutside) PostMessage(_ context.Context, _, _ string, p slackclient.Post) (string, string, error) {
	f.posts = append(f.posts, p)
	return p.Channel, "1", f.next()
}

func (f *fakeOutside) Post(_ context.Context, address *url.URL, _, _ string, body []byte) error {
	f.address, f.bodies = append(f.address, address.String()), append(f.bodies, string(body))
	return f.next()
}

func (f *fakeOutside) sent() int { return len(f.posts) + len(f.bodies) }

var teamSlack = registeredIntegration{TenantID: testTenant, Name: "team-slack", Provider: ProviderSlack, Connection: "team-slack", MCPServer: "team-slack"}

func messageDeps(t *testing.T) (*Service, *testDeps, *fakeOutside) {
	t.Helper()
	svc, deps := newTestService(t)
	cipher, err := newSecretCipher(testCipherKey)
	if err != nil {
		t.Fatal(err)
	}
	known := fakeIntegrations{teamSlack, {TenantID: testTenant, Name: "code", Provider: ProviderGitHub, Connection: "code"},
		{TenantID: "other", Name: "their-slack", Provider: ProviderSlack, Connection: "their-slack"}}
	deps.triggers.messages = messageTargets{cipher: cipher, integrations: known}
	out := &fakeOutside{}
	svc.SetMessenger(&Messenger{integrations: known, minter: out, slack: out, hooks: out, cipher: cipher, consoleURL: "https://console.example.com/"})
	return svc, deps, out
}

func personClaims() *token.PlatformClaims {
	return &token.PlatformClaims{Keelgate: token.KeelgateClaims{TenantID: testTenant, PrincipalType: token.PrincipalTypeHuman}}
}

func messageReq(name string, m MessageRequest) CreateTriggerRequest {
	return CreateTriggerRequest{Kind: KindEvent, Name: name, EventType: "agents.run.failed.v1", TargetKind: TargetKindMessage, Message: &m}
}

var (
	toSlack = MessageRequest{Channel: MessageSlack, Integration: "team-slack", SlackChannel: "C0123ABCD"}
	toWeb   = MessageRequest{Channel: MessageWebhook, URL: "https://hooks.example.com/services/SECRETPATH?k=SECRETQUERY"}
)

func mustMessage(t *testing.T, deps *testDeps, req CreateTriggerRequest) *Trigger {
	t.Helper()
	tr, err := deps.triggers.CreateTrigger(context.Background(), testTenant, personClaims(), req)
	if err != nil {
		t.Fatalf("create message trigger: %v", err)
	}
	return tr
}

func TestCreateMessageTrigger_NeedsNoAgentAndNoRight(t *testing.T) {
	_, deps, _ := messageDeps(t)
	tr := mustMessage(t, deps, messageReq("tell", toSlack))
	if len(deps.policy.created) != 0 {
		t.Errorf("grants = %v, want none", deps.policy.created)
	}
	if tr.TargetKind != TargetKindMessage || tr.AgentTypeID != "" || tr.GrantID != nil || tr.GrantIDSvc != nil || tr.PrincipalID != "" {
		t.Errorf("trigger = %+v, want no agent, principal or grant", tr)
	}
	if tr.Message == nil || tr.Message.Integration != "team-slack" || tr.Message.SlackChannel != "C0123ABCD" || tr.Message.SigningKey != "" {
		t.Errorf("message = %+v", tr.Message)
	}
	if err := deps.triggers.DeleteTrigger(context.Background(), testTenant, tr.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
}

// The address and the key are told once, to who set them. Nothing that reads the trigger later holds either.
func TestMessageAddressIsNeverReadBack(t *testing.T) {
	_, deps, _ := messageDeps(t)
	ctx := context.Background()
	tr := mustMessage(t, deps, messageReq("tell", toWeb))
	first := tr.Message.SigningKey
	if first == "" || tr.Message.URLHost != "hooks.example.com" {
		t.Fatalf("answer = %+v, want the key and the host", tr.Message)
	}
	read, err := deps.triggers.GetTrigger(ctx, testTenant, tr.ID)
	if err != nil {
		t.Fatal(err)
	}
	target, sealed, err := messageColumns(read)
	if err != nil {
		t.Fatal(err)
	}
	asJSON, _ := json.Marshal(tr)
	entity, _ := json.Marshal(newTriggerEntity(tr))
	for what, text := range map[string]string{"answer": string(asJSON), "event": string(entity), "column": string(target), "sealed column": deref(sealed)} {
		if strings.Contains(text, "SECRET") {
			t.Errorf("the %s holds the address: %s", what, text)
		}
	}
	if strings.Contains(string(target)+string(entity), first) {
		t.Error("the key is stored or told in the open")
	}

	// A new address gets a new key. The change is named in the event and its value is not.
	next := MessageRequest{Channel: MessageWebhook, URL: "https://hooks.example.com/services/OTHER"}
	updated, err := deps.triggers.UpdateTrigger(ctx, testTenant, tr.ID, personClaims(), UpdateTriggerRequest{Message: &next})
	if err != nil || updated.Message.SigningKey == "" || updated.Message.SigningKey == first {
		t.Fatalf("update = %+v, %v; want a new key", updated, err)
	}
	if renamed, err := deps.triggers.UpdateTrigger(ctx, testTenant, tr.ID, personClaims(), UpdateTriggerRequest{Name: new("other")}); err != nil || renamed.Message.SigningKey != "" {
		t.Errorf("a rename = %+v, %v; want no key", renamed.Message, err)
	}
}

func TestMessageTrigger_Refused(t *testing.T) {
	agent := &token.PlatformClaims{Keelgate: token.KeelgateClaims{TenantID: testTenant, PrincipalType: token.PrincipalTypeAgent}}
	delegated := context.WithValue(context.Background(), bearerKey{}, agentsclient.Caller{Bearer: "b", Delegation: "d"})
	with := func(change func(*CreateTriggerRequest)) CreateTriggerRequest {
		r := messageReq("tell", toSlack)
		change(&r)
		return r
	}
	for name, tc := range map[string]struct {
		ctx    context.Context
		claims *token.PlatformClaims
		req    CreateTriggerRequest
		deny   string
		want   error
	}{
		"an agent":                    {claims: agent, req: messageReq("t", toWeb), want: ErrMessagePerson},
		"an agent for a person":       {ctx: delegated, req: messageReq("t", toWeb), want: ErrMessagePerson},
		"no right to post":            {req: messageReq("t", toSlack), deny: "mcp:team-slack:conversations_add_message:use", want: ErrCallerLacksScopes},
		"no right to read events":     {req: messageReq("t", toWeb), deny: "events:read", want: ErrCallerLacksScopes},
		"another tenant's Slack":      {req: messageReq("t", MessageRequest{Channel: MessageSlack, Integration: "their-slack", SlackChannel: "C0123ABCD"}), want: ErrValidation},
		"an integration of GitHub":    {req: messageReq("t", MessageRequest{Channel: MessageSlack, Integration: "code", SlackChannel: "C0123ABCD"}), want: ErrValidation},
		"a channel name":              {req: messageReq("t", MessageRequest{Channel: MessageSlack, Integration: "team-slack", SlackChannel: "#general"}), want: ErrValidation},
		"an address inside":           {req: messageReq("t", MessageRequest{Channel: MessageWebhook, URL: "https://10.0.0.1/x"}), want: ErrValidation},
		"an address without https":    {req: messageReq("t", MessageRequest{Channel: MessageWebhook, URL: "http://hooks.example.com/x"}), want: ErrValidation},
		"no message":                  {req: with(func(r *CreateTriggerRequest) { r.Message = nil }), want: ErrValidation},
		"an agent beside it":          {req: with(func(r *CreateTriggerRequest) { r.AgentTypeID = "at-1" }), want: ErrValidation},
		"a second run":                {req: with(func(r *CreateTriggerRequest) { r.RunAgainOnLoss = new(true) }), want: ErrValidation},
		"a manual trigger":            {req: with(func(r *CreateTriggerRequest) { r.Kind, r.EventType = KindManual, "" }), want: ErrValidation},
		"a message on another target": {req: with(func(r *CreateTriggerRequest) { r.TargetKind, r.AgentTypeID, r.PromptTemplate = "", "at-1", "p" }), want: ErrValidation},
		"a field the event lacks":     {req: with(func(r *CreateTriggerRequest) { r.PromptTemplate = "{{ data.entity.nothing }}" }), want: ErrValidation},
	} {
		t.Run(name, func(t *testing.T) {
			_, deps, _ := messageDeps(t)
			if tc.deny != "" {
				deps.eval.deny = map[string]bool{tc.deny: true}
			}
			ctx, claims := tc.ctx, tc.claims
			if ctx == nil {
				ctx = context.Background()
			}
			if claims == nil {
				claims = personClaims()
			}
			if _, err := deps.triggers.CreateTrigger(ctx, testTenant, claims, tc.req); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			} else if strings.Contains(err.Error(), "10.0.0.1/x") {
				t.Errorf("the error holds the address: %v", err)
			}
			if len(deps.repo.triggers) != 0 {
				t.Error("a trigger was stored")
			}
		})
	}
}

// An agent may turn a message trigger's settings of waiting, and nothing of what it says, when, or where to.
func TestUpdateMessageTrigger_Refused(t *testing.T) {
	ctx := context.Background()
	agent := &token.PlatformClaims{Keelgate: token.KeelgateClaims{TenantID: testTenant, PrincipalType: token.PrincipalTypeAgent}}
	_, deps, _ := messageDeps(t)
	tr := mustMessage(t, deps, messageReq("tell", toSlack))
	other := toSlack
	other.SlackChannel = "C0999ZZZZ"
	for name, tc := range map[string]struct {
		claims *token.PlatformClaims
		req    UpdateTriggerRequest
		want   error
	}{
		"where, by an agent":     {agent, UpdateTriggerRequest{Message: &other}, ErrMessagePerson},
		"what, by an agent":      {agent, UpdateTriggerRequest{PromptTemplate: new("{{ data.entity.error }}")}, ErrMessagePerson},
		"which, by an agent":     {agent, UpdateTriggerRequest{EventType: new("agents.run.completed.v1")}, ErrMessagePerson},
		"to an agent":            {personClaims(), UpdateTriggerRequest{TargetKind: new(TargetKindAgent), AgentTypeID: new("at-1")}, ErrValidation},
		"an agent in the target": {personClaims(), UpdateTriggerRequest{AgentTypeID: new("at-1")}, ErrValidation},
	} {
		if _, err := deps.triggers.UpdateTrigger(ctx, testTenant, tr.ID, tc.claims, tc.req); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	if _, err := deps.triggers.UpdateTrigger(ctx, testTenant, tr.ID, personClaims(), UpdateTriggerRequest{Message: &other, PromptTemplate: new("")}); err != nil {
		t.Errorf("a person: %v", err)
	}
	starts := mustEventTrigger(t, deps, eventReq("starts"))
	if _, err := deps.triggers.UpdateTrigger(ctx, testTenant, starts.ID, personClaims(), UpdateTriggerRequest{TargetKind: new(TargetKindMessage), Message: &toSlack}); !errors.Is(err, ErrValidation) {
		t.Errorf("an agent's trigger to a message: err = %v, want ErrValidation", err)
	}
}

// ─── The text ────────────────────────────────────────────────────────────────

const commentEvent = `{"action":"created","sender":{"login":"dana","id":1},"repository":{"full_name":"acme/web"},
	"issue":{"number":12,"title":"Login <!channel> fails & burns","html_url":"https://github.com/acme/web/issues/12","body":"BODY"},
	"comment":{"html_url":"https://github.com/acme/web/issues/12#c1","body":"COMMENT <https://evil.example|click>"}}`

// githubFields are the fields a webhook fire of the trigger is queued with.
func githubFields(t *testing.T, tr Trigger, eventType, body string) map[string]string {
	t.Helper()
	adapter, ok := mustRegistry().Get(ProviderGitHub)
	if !ok {
		t.Fatal("no GitHub adapter")
	}
	doc := decodeBody([]byte(body))
	fields := triggerFields(tr, doc, nil)
	addEventSummary(fields, adapter, eventType, doc)
	fields[metaSourceLinks] = encodeJSON(sourceLinks(adapter, eventType, doc))
	return fields
}

func TestComposeMessage_DefaultHoldsTitleAndLinkOnly(t *testing.T) {
	tr := Trigger{ID: "t", Kind: KindWebhook, EventType: "issue_comment", TargetKind: TargetKindMessage, Message: &MessageTarget{Channel: MessageSlack}}
	m := composeMessage(tr, githubFields(t, tr, "issue_comment", commentEvent), ProviderGitHub, "")
	if want := "Issue #12: Login &lt;!channel&gt; fails &amp; burns\nhttps://github.com/acme/web/issues/12#c1"; m.Text != want {
		t.Errorf("text = %q, want %q", m.Text, want)
	}
	// The same words go out as they are where nothing reads them as markup.
	tr.Message = &MessageTarget{Channel: MessageWebhook}
	if m = composeMessage(tr, githubFields(t, tr, "issue_comment", commentEvent), ProviderGitHub, ""); !strings.HasPrefix(m.Text, "Issue #12: Login <!channel> fails & burns\n") {
		t.Errorf("text = %q", m.Text)
	}
	// Elsewhere a title may be the text itself, so the name stands alone.
	if m = composeMessage(tr, githubFields(t, tr, "issue_comment", commentEvent), ProviderGeneric, ""); strings.Contains(m.Text, "Login") {
		t.Errorf("text = %q, want no title", m.Text)
	}
}

func TestComposeMessage_TemplateIsTheAuthorsChoice(t *testing.T) {
	tr := Trigger{ID: "t", Kind: KindWebhook, EventType: "issue_comment", TargetKind: TargetKindMessage, Message: &MessageTarget{Channel: MessageSlack},
		PromptTemplate: "<!here> {{ comment.body }}"}
	m := composeMessage(tr, githubFields(t, tr, "issue_comment", commentEvent), ProviderGitHub, "")
	if want := "<!here> COMMENT &lt;https://evil.example|click&gt;\nhttps://github.com/acme/web/issues/12#c1"; m.Text != want {
		t.Errorf("text = %q, want %q", m.Text, want)
	}
	tr.PromptTemplate = strings.Repeat("x", maxPromptTemplateLen)
	m = composeMessage(tr, githubFields(t, tr, "issue_comment", commentEvent), ProviderGitHub, "")
	if n := len([]rune(m.Text)); n != maxMessageRunes || !strings.HasSuffix(m.Text, "/issues/12#c1") {
		t.Errorf("%d runes ending %q, want it cut with the link kept", n, m.Text[len(m.Text)-20:])
	}
}

func TestComposeMessage_PlatformEvents(t *testing.T) {
	for _, tc := range []struct {
		event, subject, want string
		entity               map[string]any
	}{
		{"agents.run.failed.v1", "runs/r-1", "A run of coder failed (sandbox lost)\nhttps://console.example.com/agents/coder/runs/r-1", map[string]any{"id": "r-1", "agent": "coder", "error": "sandbox_lost"}},
		{"agents.run.idle.v1", "runs/r-1", "A run of coder waits for a reply\nhttps://console.example.com/agents/coder/runs/r-1", map[string]any{"id": "r-1", "agent": "coder"}},
		{"triggers.trigger.autopaused.v1", "triggers/t-1", "Trigger nightly paused itself after repeated failures\nhttps://console.example.com/triggers?trigger=t-1", map[string]any{"id": "t-1", "name": "nightly"}},
		{"triggers.delivery.failed.v1", "deliveries/d-1", "Trigger nightly could not start its run\nhttps://console.example.com/triggers?tab=deliveries&delivery=d-1", map[string]any{"trigger_id": "t-1", "trigger_name": "nightly", "delivery_id": "d-1"}},
		{"inference.budget.exceeded.v1", "budgets/tenant/x", "The organization's monthly budget is used up\nhttps://console.example.com/model-gateway/budgets", map[string]any{"scope": "tenant", "window": "monthly"}},
		{"inference.budget.threshold_crossed.v1", "budgets/principal/x", "A weekly budget reached 80%\nhttps://console.example.com/model-gateway/budgets", map[string]any{"scope": "principal", "window": "weekly", "level": 80}},
		{"skills.bundle.updated.v1", "bundles/b", "Bundle reviews: updated\nhttps://console.example.com/events", map[string]any{"name": "reviews"}},
	} {
		b, _ := json.Marshal(map[string]any{"type": tc.event, "subject": tc.subject, "data": map[string]any{"entity": tc.entity}})
		tr := Trigger{ID: "t", Kind: KindEvent, EventType: tc.event, TargetKind: TargetKindMessage, Message: &MessageTarget{Channel: MessageWebhook}}
		if m := composeMessage(tr, map[string]string{eventDocField: string(b)}, "", "https://console.example.com/"); m.Text != tc.want {
			t.Errorf("%s: %q, want %q", tc.event, m.Text, tc.want)
		}
	}
}

// ─── Sending ─────────────────────────────────────────────────────────────────

// tell records an event of the run and lets the worker send.
func tell(t *testing.T, svc *Service, deps *testDeps, run string) string {
	t.Helper()
	env := envelope(t, testTenant, "agents.run.failed.v1", 0, nil, map[string]any{"id": run, "agent": "coder", "error": "agent_error"})
	var doc map[string]any
	_ = json.Unmarshal(env, &doc)
	doc["subject"] = "runs/" + run
	env, _ = json.Marshal(doc)
	if err := svc.HandleEvent(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	id := deps.repo.lastDelivery().ID
	drainOnce(NewWorker(svc, deps.repo, silentLogger()), context.Background())
	return id
}

func TestMessage_SentWithoutARun(t *testing.T) {
	for name, req := range map[string]MessageRequest{"slack": toSlack, "web": toWeb} {
		t.Run(name, func(t *testing.T) {
			svc, deps, out := messageDeps(t)
			tr := mustMessage(t, deps, messageReq("tell", req))
			id := tell(t, svc, deps, "r-1")
			if got := deps.repo.outcomeStatuses(id); !slices.Equal(got, []string{RunStatusSent}) {
				t.Fatalf("outcomes = %v, want sent", got)
			}
			if deps.agents.callCount() != 0 || deps.minter.callCount() != 0 {
				t.Error("a run was started or a trigger token minted")
			}
			if name == "slack" {
				if p := out.posts[0]; p.Channel != "C0123ABCD" || !p.NoPreview || !strings.HasPrefix(p.Text, "A run of coder failed (agent error)") {
					t.Errorf("post = %+v", p)
				}
				return
			}
			var body hookBody
			if err := json.Unmarshal([]byte(out.bodies[0]), &body); err != nil {
				t.Fatal(err)
			}
			if out.address[0] != toWeb.URL || body.DeliveryID != id || body.Trigger.ID != tr.ID || body.Event != "agents.run.failed.v1" || !strings.Contains(body.Object.URL, "/runs/r-1") {
				t.Errorf("sent %+v to %s", body, out.address[0])
			}
		})
	}
}

func TestMessage_SameThingOnceAnHour(t *testing.T) {
	svc, deps, out := messageDeps(t)
	mustMessage(t, deps, messageReq("tell", toSlack))
	tell(t, svc, deps, "r-1")
	again := tell(t, svc, deps, "r-1")
	other := tell(t, svc, deps, "r-2")
	if got := deps.repo.outcomeStatuses(again); !slices.Equal(got, []string{RunStatusRepeated}) {
		t.Errorf("the same again: %v, want repeated", got)
	}
	if got := deps.repo.outcomeStatuses(other); !slices.Equal(got, []string{RunStatusSent}) || out.sent() != 2 {
		t.Errorf("another run: %v with %d sent, want sent and 2", got, out.sent())
	}
}

func TestMessage_Failures(t *testing.T) {
	for name, tc := range map[string]struct {
		to    MessageRequest
		err   error
		waits bool
		want  string
	}{
		"slack is busy":        {toSlack, &slackclient.RateLimitError{RetryAfter: 40 * time.Minute}, true, "Slack takes no more messages"},
		"slack is away":        {toSlack, slackclient.ErrUnavailable, true, "Slack did not answer"},
		"app not in channel":   {toSlack, &slackclient.RefusedError{Code: "not_in_channel"}, false, "Invite it there"},
		"a code nobody knows":  {toSlack, &slackclient.RefusedError{Code: "odd_one"}, false, "odd_one"},
		"the web is away":      {toWeb, &messagehook.RetryError{Status: http.StatusBadGateway}, true, "status 502"},
		"the web refuses":      {toWeb, messagehook.ErrRefused, false, "refused"},
		"the address is inner": {toWeb, messagehook.ErrPrivate, false, "private network"},
		"a redirect":           {toWeb, messagehook.ErrRedirect, false, "redirect"},
	} {
		t.Run(name, func(t *testing.T) {
			svc, deps, out := messageDeps(t)
			tr := mustMessage(t, deps, messageReq("tell", tc.to))
			out.errs = []error{tc.err}
			id := tell(t, svc, deps, "r-1")
			d, runs := deps.repo.deliveryByID(id), deps.repo.deliveryRunsFor(id)
			if tc.waits {
				if len(runs) != 0 || !strings.Contains(deref(d.Reason), tc.want) {
					t.Fatalf("outcomes %+v, reason %q; want it to wait and say %q", runs, deref(d.Reason), tc.want)
				}
				deps.repo.expireWindows(tr.ID)
				drainOnce(NewWorker(svc, deps.repo, silentLogger()), context.Background())
				if got := deps.repo.outcomeStatuses(id); !slices.Equal(got, []string{RunStatusSent}) {
					t.Errorf("after the fault: %v, want sent by the same delivery", got)
				}
				return
			}
			if len(runs) != 1 || runs[0].Status != RunStatusFailed || !strings.Contains(deref(runs[0].Error), tc.want) {
				t.Fatalf("outcomes = %+v, want failed with %q", runs, tc.want)
			}
			if strings.Contains(deref(runs[0].Error), "SECRET") {
				t.Errorf("the reason holds a secret: %s", deref(runs[0].Error))
			}
			if n := deps.repo.triggers[tr.ID].ConsecutiveFailures; n != 1 {
				t.Errorf("counted %d failures, want 1", n)
			}
			// What was not said does not count as said.
			if got := deps.repo.outcomeStatuses(tell(t, svc, deps, "r-1")); !slices.Equal(got, []string{RunStatusSent}) {
				t.Errorf("the next one: %v, want sent", got)
			}
		})
	}
}

// Slack asked for 40 minutes. Sooner would only be refused again.
func TestMessage_WaitsAsLongAsSlackAsks(t *testing.T) {
	svc, deps, out := messageDeps(t)
	mustMessage(t, deps, messageReq("tell", toSlack))
	out.errs = []error{&slackclient.RateLimitError{RetryAfter: 40 * time.Minute}}
	tell(t, svc, deps, "r-1")
	if len(deps.repo.holds) != 1 || deps.repo.holds[0].delay != 40*time.Minute {
		t.Errorf("holds = %+v, want one of 40 minutes", deps.repo.holds)
	}
}

func TestMessage_IntegrationGone(t *testing.T) {
	svc, deps, out := messageDeps(t)
	mustMessage(t, deps, messageReq("tell", toSlack))
	svc.messenger.integrations = fakeIntegrations{}
	id := tell(t, svc, deps, "r-1")
	if runs := deps.repo.deliveryRunsFor(id); len(runs) != 1 || !strings.Contains(deref(runs[0].Error), `no Slack integration "team-slack"`) || out.sent() != 0 {
		t.Errorf("outcomes = %+v", runs)
	}
}

// A worker that died after it noted the message leaves the fire to another one, which must not send it again.
func TestMessage_NotSentAgainOnceNoted(t *testing.T) {
	svc, deps, out := messageDeps(t)
	tr := mustMessage(t, deps, messageReq("tell", toSlack))
	id := tell(t, svc, deps, "r-1")
	if held, err := svc.DispatchPending(context.Background(), PendingDelivery{ID: "p", TenantID: testTenant, TriggerID: tr.ID, DeliveryID: id, EnqueuedAt: time.Now()}); held || err != nil {
		t.Fatalf("dispatch = %v, %v", held, err)
	}
	if out.sent() != 1 || len(deps.repo.deliveryRunsFor(id)) != 1 {
		t.Errorf("%d sent, outcomes %v; want one of each", out.sent(), deps.repo.outcomeStatuses(id))
	}
}

func TestMessage_NeverAboutItself(t *testing.T) {
	msg := Trigger{ID: "t-1", TargetKind: TargetKindMessage, IgnoreOwnRuns: new(false)}
	about := func(typ, subject, trigger string) eventHead {
		h := eventHead{Type: typ, Subject: subject}
		h.Data.Entity.TriggerID = trigger
		return h
	}
	for name, tc := range map[string]struct {
		head eventHead
		want string
	}{
		"its failed delivery":      {about("triggers.delivery.failed.v1", "deliveries/d", "t-1"), reasonOwnMessage},
		"its own pause":            {about("triggers.trigger.autopaused.v1", "triggers/t-1", ""), reasonOwnMessage},
		"another trigger's":        {about("triggers.delivery.failed.v1", "deliveries/d", "t-2"), ""},
		"a run of a trigger of it": {about("agents.run.failed.v1", "runs/r", "t-1"), ""},
	} {
		if got := eventFilter(msg, tc.head, nil); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// ─── Declared ────────────────────────────────────────────────────────────────

func TestDeclaredMessage(t *testing.T) {
	spec := v1alpha1.TriggerSpec{Kind: KindEvent, EventType: "agents.run.failed.v1",
		Message: &v1alpha1.Message{Slack: v1alpha1.SlackMessage{Integration: "team-slack", Channel: "C0123ABCD"}}, Enabled: true}
	item := triggerItem(t, "uid-1", spec, nil)
	_, deps, _ := messageDeps(t)
	res, err := deps.triggers.Apply(context.Background(), item)
	if err != nil || res.Outcome != declarative.OutcomeProjected {
		t.Fatalf("Apply = %+v, %v", res, err)
	}
	stored := deps.repo.triggers[res.ID]
	if stored.TargetKind != TargetKindMessage || stored.Message == nil || stored.Message.SlackChannel != "C0123ABCD" {
		t.Errorf("stored = %+v", stored)
	}
	before := stored.UpdatedAt
	if res, err = deps.triggers.Apply(context.Background(), item); err != nil || res.Outcome != declarative.OutcomeProjected || !deps.repo.triggers[res.ID].UpdatedAt.Equal(before) {
		t.Errorf("a second apply = %+v, %v; want nothing written", res, err)
	}

	// A file in a repository gets no more than the person who approved its import.
	item.UID, item.Import = "repo-uid", &declarative.ImportTerms{Ceiling: []string{"triggers:write", "events:read"}}
	_, deps, _ = messageDeps(t)
	if res, err = deps.triggers.Apply(context.Background(), item); err != nil || res.Outcome != declarative.OutcomeInvalid || !strings.Contains(res.Message, "mcp:team-slack:conversations_add_message:use") {
		t.Errorf("without the right to post: %+v, %v", res, err)
	}
	item.Import.Ceiling = append(item.Import.Ceiling, "mcp:team-slack:conversations_add_message:use")
	if res, err = deps.triggers.Apply(context.Background(), item); err != nil || res.Outcome != declarative.OutcomeProjected {
		t.Errorf("with it: %+v, %v", res, err)
	}
}

// hostDown is a message of Alertmanager about hosts that are down, each since a time.
func hostDown(group, status string, hosts ...string) string {
	var alerts []string
	for _, host := range hosts {
		name, since, _ := strings.Cut(host, " since ")
		alerts = append(alerts, `{"status":"`+status+`","labels":{"alertname":"HostDown","instance":"`+name+`"},"startsAt":"2026-12-27T`+cmp.Or(since, "05:00")+`:00Z",`+
			`"generatorURL":"https://prometheus.example.com/graph?g0.expr=up+%3D%3D+0"}`)
	}
	common := `"alertname":"HostDown"`
	if len(hosts) == 1 {
		name, _, _ := strings.Cut(hosts[0], " since ")
		common += `,"instance":"` + name + `"`
	}
	return `{"receiver":"agents","status":"` + status + `","groupKey":"` + group + `","commonLabels":{` + common + `},"alerts":[` + strings.Join(alerts, ",") + `]}`
}

// The link of an alert is often the page of its rule, so two alerts share it.
// Each of them is said, and so is one that fires again. A repeat is not.
func TestMessage_AlertsOfOneRule(t *testing.T) {
	const link = "\nhttps://prometheus.example.com/graph?g0.expr=up+%3D%3D+0"
	for name, c := range map[string]struct{ bodies, want []string }{
		"a group for each host": {
			[]string{hostDown("db-1", "firing", "db-1"), hostDown("db-2", "firing", "db-2")},
			[]string{"Firing: HostDown (db-1)", "Firing: HostDown (db-2)"},
		},
		"one group for the rule": {
			[]string{hostDown("rule", "firing", "db-1"), hostDown("rule", "firing", "db-1", "db-2")},
			[]string{"Firing: HostDown (db-1)", "Firing: HostDown (2 alerts)"},
		},
		"it fires again": {
			[]string{hostDown("db-1", "firing", "db-1"), hostDown("db-1", "firing", "db-1 since 05:20")},
			[]string{"Firing: HostDown (db-1)", "Firing: HostDown (db-1)"},
		},
		"a repeat with other words": {
			[]string{hostDown("rule", "firing", "db-1", "db-2"), strings.Replace(hostDown("rule", "firing", "db-2", "db-1"), `"receiver"`, `"version":"4","receiver"`, 1)},
			[]string{"Firing: HostDown (2 alerts)"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			svc, deps, out := messageDeps(t)
			src := alertSource(t, deps, ProviderAlertmanager)
			mustMessage(t, deps, CreateTriggerRequest{
				Kind: KindWebhook, SourceID: src.ID, Name: "tell", EventType: eventAlertFiring, TargetKind: TargetKindMessage, Message: &toSlack,
			})
			for _, body := range c.bodies {
				if _, err := svc.Ingest(t.Context(), src.ID, http.Header{"Authorization": {"Bearer " + src.Secret}}, []byte(body)); err != nil {
					t.Fatal(err)
				}
				drainPending(t, svc, deps.repo)
			}
			var got []string
			for _, p := range out.posts {
				got = append(got, strings.TrimSuffix(p.Text, link))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("sent %q, want %q", got, c.want)
			}
		})
	}
}

func TestSayAlert(t *testing.T) {
	alert := integrations.Alert{Status: integrations.AlertFiring, Key: "k", Title: "Disk full on db-1", Resource: "db-1", StartedAt: "2026-12-27T05:00:00Z"}
	first := sayAlert(alert, nil)
	if first.Text != "Firing: Disk full on db-1" {
		t.Errorf("text = %q", first.Text)
	}
	for name, change := range map[string]func(*integrations.Alert){
		"another alert":  func(a *integrations.Alert) { a.Key = "k2" },
		"it fires again": func(a *integrations.Alert) { a.StartedAt = "2026-12-27T05:20:00Z" },
		"it is over":     func(a *integrations.Alert) { a.Status = integrations.AlertResolved },
	} {
		other := alert
		if change(&other); sayAlert(other, nil).About == first.About {
			t.Errorf("%s: is taken for the same", name)
		}
	}
	repeat := alert
	repeat.Text, repeat.Severity = "p95 is 1.4 s", "high"
	if sayAlert(repeat, nil).About != first.About {
		t.Error("a repeat with another value is taken for something new")
	}
}
