package triggers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// fillTemplate writes the address and the secret of a source into a text of a template.
func fillTemplate(text string, src *SourceResponse) string {
	return strings.NewReplacer("[[address]]", "https://keelgate.example.com"+src.WebhookPath, "[[secret]]", src.Secret).Replace(text)
}

// templatePayload is what the tool sends: its own body, or the pasted payload with its variables filled in.
func templatePayload(t *testing.T, tmpl sourceTemplateFile, body string, values map[string]string) string {
	t.Helper()
	if body != "" {
		return body
	}
	for _, step := range tmpl.Steps {
		for _, c := range step.Copy {
			if !c.Payload {
				continue
			}
			// The longest name first, as $ALERT_TITLE holds $ALERT.
			names := slices.SortedFunc(maps.Keys(values), func(a, b string) int { return len(b) - len(a) })
			out := c.Text
			for _, name := range names {
				quoted, _ := json.Marshal(values[name])
				out = strings.ReplaceAll(out, name, string(quoted[1:len(quoted)-1]))
			}
			return out
		}
	}
	t.Fatal("the template has no payload, and the example no body")
	return ""
}

// templateHeaders are the headers of a delivery of the tool, for the methods
// a template uses. One that signs in another way needs its case here.
func templateHeaders(t *testing.T, tmpl sourceTemplateFile, secret, body string) http.Header {
	t.Helper()
	verification, _ := tmpl.Source.Config["verification"].(map[string]any)
	text := func(key, otherwise string) string {
		if v, ok := verification[key].(string); ok {
			return v
		}
		return otherwise
	}
	switch method := text("method", genericBearer); method {
	case genericBearer:
		return http.Header{http.CanonicalHeaderKey(text("header", authorizationHeader)): {text("prefix", "Bearer ") + secret}}
	case genericBasic:
		return http.Header{authorizationHeader: {"Basic " + base64.StdEncoding.EncodeToString([]byte(text("username", "")+":"+secret))}}
	case genericHMACSHA256:
		headers, signed := http.Header{}, body
		if ts, ok := verification["timestamp"].(map[string]any); ok {
			now := strconv.FormatInt(time.Now().Unix(), 10)
			headers.Set(ts["header"].(string), now)
			signed = strings.NewReplacer(timestampSlot, now, bodySlot, body).Replace(ts["signed_text"].(string))
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(signed))
		headers.Set(text("header", ""), text("prefix", "")+hex.EncodeToString(mac.Sum(nil)))
		return headers
	default:
		t.Fatalf("no headers for a source with %s", method)
		return nil
	}
}

// Every template, as it is written: its source is created, its trigger too, and
// its examples arrive. A new template needs nothing here.
func TestSourceTemplates_EachWorksAsWritten(t *testing.T) {
	templates, err := readSourceTemplates(sourceTemplateFiles)
	if err != nil {
		t.Fatalf("read the templates: %v", err)
	}
	if len(templates) == 0 {
		t.Fatal("no templates")
	}
	for _, tmpl := range templates {
		t.Run(tmpl.ID, func(t *testing.T) {
			svc, deps := newTestService(t)
			src, err := deps.sources.CreateSource(t.Context(), testTenant, CreateSourceRequest{Name: tmpl.ID, Provider: tmpl.Source.Provider, Config: tmpl.Source.Config})
			if err != nil {
				t.Fatalf("create the source: %v", err)
			}
			secret, triggers := src.Secret, map[string]string{}
			if slices.ContainsFunc(tmpl.Steps, func(s SourceTemplateStep) bool { return s.TakesSecret }) {
				secret = "the-secret-of-the-tool"
				if _, err = deps.sources.UpdateSource(t.Context(), testTenant, src.ID, UpdateSourceRequest{RotateSecret: true, SigningSecret: secret}); err != nil {
					t.Fatalf("take the secret of the tool: %v", err)
				}
			}
			for _, trigger := range tmpl.Triggers {
				tr, err := deps.triggers.CreateTrigger(t.Context(), testTenant, nil, CreateTriggerRequest{
					Name: trigger.Name, SourceID: src.ID, AgentTypeID: "at-1", EventType: trigger.EventType, MatchCondition: trigger.MatchCondition,
					AlertOver: trigger.AlertOver, PromptTemplate: trigger.Prompt, AdmissionSettings: AdmissionSettings{MaxParallel: trigger.MaxParallel},
				})
				if err != nil {
					t.Fatalf("create the trigger %q: %v", trigger.Name, err)
				}
				triggers[tr.ID] = trigger.Name
			}
			var pasted strings.Builder
			for _, step := range tmpl.Steps {
				for _, c := range step.Copy {
					pasted.WriteString(fillTemplate(c.Text, src) + "\n")
				}
			}
			if !strings.Contains(pasted.String(), src.WebhookPath) || secret == src.Secret && !strings.Contains(pasted.String(), secret) {
				t.Errorf("what is pasted lacks the address or the secret:\n%s", pasted.String())
			}
			if len(tmpl.Examples) == 0 {
				t.Fatal("no examples")
			}

			values := map[string]string{}
			for _, ex := range tmpl.Examples {
				maps.Copy(values, ex.Values)
				body := templatePayload(t, tmpl, ex.Body, values)
				if left := regexp.MustCompile(`\$[A-Z][A-Z_]+|\{\{[^}]*\}\}`).FindString(body); left != "" || !json.Valid([]byte(body)) {
					t.Fatalf("%s: %q is left open, or the body is no JSON:\n%s", ex.Name, left, body)
				}
				headers := templateHeaders(t, tmpl, secret, body)
				for name, value := range ex.Headers {
					headers.Set(name, value)
				}
				started, told := deps.agents.callCount(), len(deps.agents.messages)
				out, err := svc.Ingest(t.Context(), src.ID, headers, []byte(body))
				if err != nil || out.Outcome != IngestAccepted {
					t.Fatalf("%s: Ingest = %v, %v", ex.Name, out.Outcome, err)
				}
				drainPending(t, svc, deps.repo)
				all := deps.repo.allDeliveries()
				got := all[len(all)-1]
				if got.EventType != ex.EventType || (got.Reason != nil) != ex.Unread {
					t.Errorf("%s: event type %q with the reason %q, want %q and unread %t", ex.Name, got.EventType, deref(got.Reason), ex.EventType, ex.Unread)
				}
				var starts []string
				for _, call := range deps.agents.calls[started:] {
					starts = append(starts, triggers[call.triggerID])
					i := slices.IndexFunc(tmpl.Triggers, func(tr SourceTemplateTrigger) bool { return tr.Name == triggers[call.triggerID] })
					checkTemplatePrompt(t, ex.Name, tmpl.Triggers[i].Prompt, call.initialMessage)
				}
				// Triggers of one source start in any order.
				slices.Sort(starts)
				if tells := len(deps.agents.messages) > told; strings.Join(starts, ", ") != ex.Starts || tells != ex.Tells {
					t.Errorf("%s: started %q, told a run %t, want %q and %t", ex.Name, starts, tells, ex.Starts, ex.Tells)
				}
				// The tool sends the same event again when it got no answer.
				if out, err := svc.Ingest(t.Context(), src.ID, headers, []byte(body)); err != nil || out.Outcome != IngestDuplicate {
					t.Errorf("%s, sent again: %v, %v, want a repeat", ex.Name, out.Outcome, err)
				}
			}
		})
	}
}

// checkTemplatePrompt fails for a field the prompt names and the delivery leaves empty.
func checkTemplatePrompt(t *testing.T, example, tmpl, prompt string) {
	t.Helper()
	_, block, _ := strings.Cut(prompt, deliveryDataPreamble)
	var data map[string]string
	if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimSpace(block), "</delivery-data>")), &data); err != nil {
		t.Fatalf("%s: read the data of the prompt: %v\n%s", example, err, prompt)
	}
	for _, key := range placeholderKeys(tmpl) {
		if data[key] == "" {
			t.Errorf("%s: {{ %s }} is empty", example, key)
		}
	}
}

func TestSourceTemplates_ATemplateThatDoesNotHoldFailsStartup(t *testing.T) {
	good, err := sourceTemplateFiles.ReadFile("templates/datadog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ old, new, want string }{
		"fine":               {"name: Datadog", "name: Datadog EU", ""},
		"unknown key":        {"icon: datadog", "icon: datadog\nlogo: x", "unknown field"},
		"no docs":            {"docs: https://", "docs: http://", "https docs page"},
		"no day":             {`checked: "2026-12-27"`, `checked: last week`, "are days"},
		"config":             {"method: bearer", "method: magic", "verification.method"},
		"status word":        {"Recovered: resolved", "Recovered: fine", "status_words"},
		"unknown provider":   {"provider: alert", "provider: datadog", "no sources to create"},
		"of an integration":  {"provider: alert", "provider: github", "no sources to create"},
		"unknown slot":       {"[[address]]", "[[url]]", "[[url]] stands for nothing"},
		"secret never shown": {"[[secret]]", "x", "must use [[secret]], or ask"},
		"unknown event":      {"event_type: alert.firing\n    alert_over", "event_type: alert.fired\n    alert_over", "no event of alert"},
		"alert_over":         {"alert_over: tell", "alert_over: close", "alert_over must be"},
	} {
		file := strings.Replace(string(good), c.old, c.new, 1)
		if file == string(good) {
			t.Fatalf("%s: the template no longer holds %q", name, c.old)
		}
		err := mustRegistryCopy().addTemplates(fstest.MapFS{"templates/x.yaml": {Data: []byte(file)}})
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "x")) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func mustRegistryCopy() *Registry {
	r := *mustRegistry()
	r.templates = nil
	return &r
}

func TestAlertSource_StatusWords(t *testing.T) {
	a := newAlertSourceAdapter()
	config := func(words any) map[string]any {
		return map[string]any{"verification": bearerVerification, statusWordsKey: words}
	}
	for name, words := range map[string]any{
		"no object":     "Triggered",
		"unknown":       map[string]any{"Triggered": "open"},
		"no text":       map[string]any{"Triggered": 1},
		"empty word":    map[string]any{" ": "firing"},
		"long word":     map[string]any{strings.Repeat("x", 65): "firing"},
		"contradiction": map[string]any{"OK": "firing", "ok": "resolved"},
	} {
		if err := a.ValidateConfig(config(words)); err == nil || !strings.Contains(err.Error(), "status_words") {
			t.Errorf("%s: %v, want it refused", name, err)
		}
	}
	configured, err := a.ForSource(config(map[string]any{"No Data": "firing", "Recovered": "resolved"}))
	if err != nil {
		t.Fatalf("ForSource: %v", err)
	}
	for word, want := range map[string]string{
		"No Data": "alert.firing", " RECOVERED ": "alert.resolved", "firing": "alert.firing", "Muted": "",
	} {
		body, _ := json.Marshal(map[string]any{"alert": map[string]any{"status": word, "key": "k", "title": "t"}})
		if got := configured.EventType(nil, body); got != want {
			t.Errorf("%q = %q, want %q", word, got, want)
		}
	}
	body := []byte(`{"alert":{"status":"Muted","key":"k","title":"t"}}`)
	if got := deref(unreadableReason(configured, body)); !strings.Contains(got, `not "muted"`) {
		t.Errorf("reason = %q, want it to name the word", got)
	}
}

func TestSourceTemplates_Served(t *testing.T) {
	_, deps := newTestService(t)
	got := deps.sources.SourceTemplates().Templates
	i := slices.IndexFunc(got, func(tm SourceTemplate) bool { return tm.ID == "datadog" })
	if i < 0 || got[i].Name != "Datadog" || got[i].Tried != "" {
		t.Fatalf("templates = %+v", got)
	}
	raw, err := json.Marshal(got[i])
	if err != nil || strings.Contains(string(raw), "examples") {
		t.Errorf("served = %s, %v, want no examples", raw, err)
	}
}

// consoleTemplates is what the stories and tests of the console show.
const consoleTemplates = "../../../frontend/src/app/(dashboard)/triggers/_components/trigger-wizard/source-templates.json"

// The console's copy is the templates as they are served. After a change of a
// template, UPDATE_CONSOLE_TEMPLATES=1 writes it again, and prettier lays it out.
func TestSourceTemplates_TheConsoleTestsWithTheseTemplates(t *testing.T) {
	served, err := json.MarshalIndent(mustRegistry().templates, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("UPDATE_CONSOLE_TEMPLATES") != "" {
		if err := os.WriteFile(consoleTemplates, append(served, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(consoleTemplates)
	if err != nil {
		t.Fatalf("read the console's templates: %v", err)
	}
	var copied, want any
	if json.Unmarshal(raw, &copied) != nil || json.Unmarshal(served, &want) != nil || !reflect.DeepEqual(copied, want) {
		t.Error("the console's templates are out of step: run this test with UPDATE_CONSOLE_TEMPLATES=1")
	}
}

// Grafana repeats an alert that still fires, often with the same text. That is a
// new event, and Grafana trying one message again is not, though it signs a new time.
func TestSourceTemplates_GrafanaRepeatsAnAlert(t *testing.T) {
	templates, err := readSourceTemplates(sourceTemplateFiles)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := templates[slices.IndexFunc(templates, func(f sourceTemplateFile) bool { return f.ID == "grafana" })]
	svc, deps := newTestService(t)
	src, err := deps.sources.CreateSource(t.Context(), testTenant, CreateSourceRequest{Name: "g", Provider: tmpl.Source.Provider, Config: tmpl.Source.Config})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = deps.triggers.CreateTrigger(t.Context(), testTenant, nil, CreateTriggerRequest{
		Name: "a", SourceID: src.ID, AgentTypeID: "at-1", EventType: eventAlertFiring, AlertOver: AlertOverTell, PromptTemplate: tmpl.Triggers[0].Prompt,
	}); err != nil {
		t.Fatal(err)
	}
	body := tmpl.Examples[0].Body
	send := func(want IngestOutcome) {
		t.Helper()
		out, err := svc.Ingest(t.Context(), src.ID, templateHeaders(t, tmpl, src.Secret, body), []byte(body))
		if err != nil || out.Outcome != want {
			t.Fatalf("Ingest = %v, %v, want %v", out.Outcome, err, want)
		}
		drainPending(t, svc, deps.repo)
	}
	pass := func(d time.Duration) {
		deps.repo.mu.Lock()
		defer deps.repo.mu.Unlock()
		for k, row := range deps.repo.replayKeys {
			row.seenAt = row.seenAt.Add(-d)
			deps.repo.replayKeys[k] = row
		}
	}
	send(IngestAccepted)
	// As long as a captured request would pass, its text starts nothing.
	pass(2 * signedTimestampWindow)
	send(IngestDuplicate)
	if n := deps.agents.callCount(); n != 1 {
		t.Fatalf("%d runs, want one", n)
	}
	pass(4 * time.Hour)
	send(IngestAccepted)
	if n := len(deps.agents.messages); n != 1 {
		t.Errorf("%d messages to the open run, want one", n)
	}
	deps.repo.closedRuns = map[string]bool{"run-1": true}
	pass(4 * time.Hour)
	send(IngestAccepted)
	if n := deps.agents.callCount(); n != 2 {
		t.Errorf("%d runs, want a second one after the first has ended", n)
	}
}
