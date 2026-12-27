package triggers

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// groupedAlerts is a notification as Alertmanager's documentation gives it: two
// alerts of one group that share their name and severity but not their instance.
const groupedAlerts = `{
	"version": "4", "groupKey": "{}:{alertname=\"HighLatency\"}", "truncatedAlerts": 1, "status": "firing", "receiver": "keelgate",
	"groupLabels": {"alertname": "HighLatency"},
	"commonLabels": {"alertname": "HighLatency", "severity": "warning", "service": "checkout"},
	"commonAnnotations": {"summary": "Checkout is slow"},
	"externalURL": "https://am.example.com",
	"alerts": [
		{"status": "firing", "labels": {"instance": "web-1"}, "annotations": {"description": "web-1 answers in 4 s"}, "startsAt": "2026-12-27T10:05:00Z", "generatorURL": "https://prom.example.com/graph?g0=a"},
		{"status": "firing", "labels": {"instance": "web-2"}, "annotations": {"description": "web-2 answers in 9 s"}, "startsAt": "2026-12-27T10:01:00Z"}
	]
}`

func alertFields(t *testing.T, aa alertAdapter, body string) map[string]string {
	t.Helper()
	doc := withAlert(aa, decodeBody([]byte(body)))
	out := map[string]string{}
	for _, f := range mustRegistry().Catalog(ProviderAlert).Fields("alert.firing") {
		if after, ok := strings.CutPrefix(f.Path, "alert."); ok {
			out[after] = resolvePath(doc, f.Path)
		}
	}
	return out
}

func TestAlert_AlertmanagerDocument(t *testing.T) {
	got := alertFields(t, &alertmanagerAdapter{}, groupedAlerts)
	want := map[string]string{
		"status": "firing", "key": `{}:{alertname="HighLatency"}`, "severity": "medium", "severity_word": "warning",
		"title": "Checkout is slow", "resource": "checkout", "url": "https://prom.example.com/graph?g0=a",
		"started_at": "2026-12-27T10:01:00Z", "count": "3", "tool": "alertmanager",
		// The two alerts say different things, so neither speaks for the group.
		"text": "",
	}
	if len(got) != len(want) {
		t.Errorf("fields = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("alert.%s = %q, want %q", k, got[k], v)
		}
	}
	// What Alertmanager sent stays readable.
	doc := withAlert(&alertmanagerAdapter{}, decodeBody([]byte(groupedAlerts)))
	if got := resolvePath(doc, "alerts.1.labels.instance"); got != "web-2" {
		t.Errorf("alerts.1.labels.instance = %q", got)
	}
}

// A severity that the tool does not say, or says in a word nobody agreed on,
// stays empty. The word of the tool is there to read.
func TestAlert_SeverityIsNeverGuessed(t *testing.T) {
	for word, want := range map[string]string{
		"critical": "critical", "Critical": "critical", " P1 ": "critical", "error": "high", "warning": "medium", "info": "info",
		"": "", "page": "", "none": "", "sev-1": "", "criticality": "",
	} {
		body := `{"groupKey":"g","status":"firing","commonLabels":{"severity":` + string(mustJSON(t, word)) + `}}`
		got := alertFields(t, &alertmanagerAdapter{}, body)
		if got["severity"] != want || got["severity_word"] != word {
			t.Errorf("%q: severity = %q, word = %q, want %q and the word", word, got["severity"], got["severity_word"], want)
		}
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAlertSource_ConfigValidation(t *testing.T) {
	a := newAlertSourceAdapter()
	for name, c := range map[string]map[string]any{
		"bearer":      methodConfig(genericBearer),
		"hmac":        hmacConfig("X-Sig", "", ""),
		"with an id":  byField(bearerVerification, "id"),
		"basic":       verificationConfig("method", genericBasic, "username", "zabbix"),
		"std webhook": methodConfig(genericStandardWebhooks),
	} {
		if err := a.ValidateConfig(c); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		src, err := a.ForSource(c)
		if err != nil || src.Provider() != ProviderAlert || categoryOf(src) != CategoryAlert {
			t.Errorf("%s: ForSource = %v, %v", name, src, err)
		}
		_, supplied := src.(suppliedSecretChecker)
		method := c["verification"].(map[string]any)["method"]
		if want := method == genericHMACSHA256 || method == genericStandardWebhooks; supplied != want {
			t.Errorf("%s: takes a supplied secret = %v, want %v", name, supplied, want)
		}
	}
	for name, c := range map[string]map[string]any{
		"nothing":     nil,
		"event type":  {"verification": bearerVerification, "event_type": map[string]any{"path": "type"}},
		"attribution": {"verification": bearerVerification, "attribution": map[string]any{}},
		"unknown":     {"verification": bearerVerification, "tool": "datadog"},
	} {
		if err := a.ValidateConfig(c); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v, want ErrValidation", name, err)
		}
	}
}

// The catalog offers the same alert fields on every tool, and the fields of the
// tool beside them.
func TestAlert_Catalogs(t *testing.T) {
	r := mustRegistry()
	paths := func(provider, event string) []string {
		var out []string
		for _, f := range r.Catalog(provider).Fields(event) {
			out = append(out, f.Path)
		}
		return out
	}
	shared := slices.DeleteFunc(paths(ProviderAlert, "alert.firing"), func(p string) bool { return !strings.HasPrefix(p, "alert.") })
	if len(shared) != 11 {
		t.Fatalf("alert fields = %v, want the 11 of the document", shared)
	}
	am := paths(ProviderAlertmanager, "alert.firing")
	for _, p := range append(shared, "commonLabels.<name>", "alerts.0.startsAt", metaEventType) {
		if !slices.Contains(am, p) {
			t.Errorf("Alertmanager lacks %s", p)
		}
	}
	if got := r.Catalog(ProviderAlertmanager).EventTypes(); !slices.Equal(got, []string{"alert.firing", "alert.resolved"}) {
		t.Errorf("Alertmanager events = %v, want its two", got)
	}
	if got := r.Catalog(ProviderAlert).EventTypes(); !slices.Equal(got, []string{"alert.acknowledged", "alert.firing", "alert.resolved"}) {
		t.Errorf("alert events = %v", got)
	}
}

const alertPrompt = "Look at {{ alert.title }} on {{ alert.resource }} ({{ alert.severity }}, {{ alert.key }})."

func alertSource(t *testing.T, deps *testDeps, provider string) *SourceResponse {
	t.Helper()
	req := CreateSourceRequest{Name: provider, Provider: provider}
	if provider == ProviderAlert {
		req.Config = methodConfig(genericBearer)
	}
	src, err := deps.sources.CreateSource(t.Context(), testTenant, req)
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	return src
}

func alertTrigger(t *testing.T, deps *testDeps, sourceID, prompt string, condition map[string][]string) {
	t.Helper()
	if _, err := deps.triggers.CreateTrigger(t.Context(), testTenant, nil, CreateTriggerRequest{
		Name: "answer", SourceID: sourceID, EventType: "alert.firing", AgentTypeID: "at-1", AgentSlug: "code-reviewer",
		MatchCondition: condition, PromptTemplate: prompt,
	}); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
}

func sendAlert(t *testing.T, svc *Service, deps *testDeps, src *SourceResponse, body string) string {
	t.Helper()
	before := deps.agents.callCount()
	out, err := svc.Ingest(t.Context(), src.ID, http.Header{"Authorization": {"Bearer " + src.Secret}}, []byte(body))
	if err != nil || out.Outcome != IngestAccepted {
		t.Fatalf("Ingest = %v, %v", out.Outcome, err)
	}
	drainPending(t, svc, deps.repo)
	if deps.agents.callCount() == before {
		return ""
	}
	call, _ := deps.agents.lastCall()
	return call.initialMessage
}

// One trigger, with one prompt and one condition, answers Alertmanager and a
// tool that sends the document itself.
func TestIngest_OneTriggerForEveryAlertTool(t *testing.T) {
	bodies := map[string]string{
		ProviderAlertmanager: groupedAlerts,
		ProviderAlert: `{"alert": {"status": "firing", "key": "{}:{alertname=\"HighLatency\"}", "severity": "P3",
			"title": "Checkout is slow", "resource": "checkout", "tool": "datadog"}, "monitor_id": 17}`,
	}
	prompts := map[string]string{}
	for provider, body := range bodies {
		svc, deps := newTestService(t)
		src := alertSource(t, deps, provider)
		alertTrigger(t, deps, src.ID, alertPrompt, map[string][]string{"alert.severity": {"critical", "medium"}})
		prompts[provider] = sendAlert(t, svc, deps, src, body)
	}
	if prompts[ProviderAlert] == "" || prompts[ProviderAlert] != prompts[ProviderAlertmanager] {
		t.Errorf("prompts differ:\n%s\n---\n%s", prompts[ProviderAlertmanager], prompts[ProviderAlert])
	}
	if !strings.Contains(prompts[ProviderAlert], `"alert.title": "Checkout is slow"`) {
		t.Errorf("prompt = %s", prompts[ProviderAlert])
	}
}

// A trigger on Alertmanager from before the document starts the run it started.
func TestIngest_AlertmanagerTriggersKeepTheirFields(t *testing.T) {
	svc, deps := newTestService(t)
	src := alertSource(t, deps, ProviderAlertmanager)
	alertTrigger(t, deps, src.ID, "{{ commonLabels.alertname }} on {{ alerts.1.labels.instance }}, {{ status }}",
		map[string][]string{"commonLabels.severity": {"warning"}})
	got := sendAlert(t, svc, deps, src, groupedAlerts)
	want := renderWebhookPrompt("{{ commonLabels.alertname }} on {{ alerts.1.labels.instance }}, {{ status }}", map[string]string{
		"commonLabels.alertname": "HighLatency", "alerts.1.labels.instance": "web-2", "status": "firing",
	})
	if got != want {
		t.Errorf("prompt = %s\nwant %s", got, want)
	}
	event := deps.agents.calls[0].event
	if event == nil || event.Actor.Name != "Alertmanager" || event.Object.Label != "HighLatency" {
		t.Errorf("summary = %+v, want the one of before", event)
	}
}

// What a tool sends beside the document, and in it, stays readable.
func TestAlertSource_OtherFieldsStayReadable(t *testing.T) {
	doc := withAlert(newAlertSourceAdapter(), decodeBody([]byte(
		`{"alert":{"status":"Firing","key":"k","title":"t","severity":"high","severity_word":"SEV-2","team":"payments"},"runbook":{"url":"https://x"}}`)))
	for path, want := range map[string]string{
		"alert.status": "firing", "alert.severity": "high", "alert.severity_word": "SEV-2", "alert.team": "payments", "runbook.url": "https://x",
	} {
		if got := resolvePath(doc, path); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
}

// A payload that is no alert starts nothing, and its delivery says why.
func TestIngest_NoAlertSaysWhy(t *testing.T) {
	for body, reason := range map[string]string{
		`{"title":"x"}`:    "the payload is not an alert: it has no object named alert",
		`{"alert":"down"}`: "the payload is not an alert: it has no object named alert",
		`not json`:         "the payload is not an alert: it has no object named alert",
		`{"alert":{"key":"k","title":"t","status":"open"}}`:   "the payload is not an alert: its status must be firing, acknowledged or resolved, not \"open\"",
		`{"alert":{"title":"t","status":"firing"}}`:           "the payload is not an alert: it has no key",
		`{"alert":{"key":"k","title":" ","status":"firing"}}`: "the payload is not an alert: it has no title",
	} {
		svc, deps := newTestService(t)
		src := alertSource(t, deps, ProviderAlert)
		alertTrigger(t, deps, src.ID, alertPrompt, nil)
		if prompt := sendAlert(t, svc, deps, src, body); prompt != "" {
			t.Errorf("%s started a run", body)
		}
		all := deps.repo.allDeliveries()
		if got := deref(all[len(all)-1].Reason); got != reason {
			t.Errorf("%s: reason = %q, want %q", body, got, reason)
		}
	}
}

func TestAlertSource_SummaryAndLink(t *testing.T) {
	a := newAlertSourceAdapter()
	read := func(status, url string) any {
		return withAlert(a, decodeBody([]byte(`{"alert":{"status":"`+status+`","key":"k","title":"Disk full","text":"97 %","severity":"P2","resource":"db-1","count":4,"tool":"zabbix","url":"`+url+`"}}`)))
	}
	doc := read(integrations.AlertAcknowledged, "https://zabbix.example.com/1")
	s := a.EventSummary("alert.acknowledged", doc)
	if s == nil || s.Actor.Name != "zabbix" || s.Verb != "acknowledged" || s.Object.Label != "Disk full" ||
		!slices.Equal(s.Preview.Facts, []string{"high", "db-1", "4 alerts"}) || s.Preview.Status.Tone != "" {
		t.Errorf("summary = %+v", s)
	}
	if links := a.Objects("", doc); len(links) != 1 || links[0].URL != "https://zabbix.example.com/1" {
		t.Errorf("links = %+v", links)
	}
	if links := a.Objects("", read(integrations.AlertFiring, "javascript:alert(1)")); links != nil {
		t.Errorf("an unsafe link was kept: %+v", links)
	}
}
