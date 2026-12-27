package triggers

import (
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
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
				out = strings.ReplaceAll(out, name, strings.Trim(string(quoted), `"`))
			}
			return out
		}
	}
	t.Fatal("the template has no payload, and the example no body")
	return ""
}

// templateHeaders are the headers of a delivery of the tool, for the methods
// whose secret stands in one. A template that signs needs its case here.
func templateHeaders(t *testing.T, tmpl sourceTemplateFile, secret string) http.Header {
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
			if _, err = deps.triggers.CreateTrigger(t.Context(), testTenant, nil, CreateTriggerRequest{
				Name: tmpl.ID, SourceID: src.ID, AgentTypeID: "at-1", EventType: tmpl.Trigger.EventType,
				AlertOver: tmpl.Trigger.AlertOver, PromptTemplate: tmpl.Trigger.Prompt,
			}); err != nil {
				t.Fatalf("create the trigger: %v", err)
			}
			var pasted strings.Builder
			for _, step := range tmpl.Steps {
				for _, c := range step.Copy {
					pasted.WriteString(fillTemplate(c.Text, src) + "\n")
				}
			}
			if !strings.Contains(pasted.String(), src.WebhookPath) || !strings.Contains(pasted.String(), src.Secret) || strings.Contains(pasted.String(), "[[") {
				t.Errorf("what is pasted lacks the address or the secret, or has an open slot:\n%s", pasted.String())
			}
			if len(tmpl.Examples) == 0 {
				t.Fatal("no examples")
			}

			headers, values := templateHeaders(t, tmpl, src.Secret), map[string]string{}
			for _, ex := range tmpl.Examples {
				maps.Copy(values, ex.Values)
				body := templatePayload(t, tmpl, ex.Body, values)
				if left := regexp.MustCompile(`\$[A-Z][A-Z_]+`).FindString(body); left != "" || !json.Valid([]byte(body)) {
					t.Fatalf("%s: %q is left open, or the body is no JSON:\n%s", ex.Name, left, body)
				}
				started, told := deps.agents.callCount(), len(deps.agents.messages)
				out, err := svc.Ingest(t.Context(), src.ID, headers, []byte(body))
				if err != nil || out.Outcome != IngestAccepted {
					t.Fatalf("%s: Ingest = %v, %v", ex.Name, out.Outcome, err)
				}
				drainPending(t, svc, deps.repo)
				all := deps.repo.allDeliveries()
				got := all[len(all)-1]
				if got.EventType != ex.EventType || got.Reason != nil {
					t.Errorf("%s: event type %q with the reason %q, want %q and none", ex.Name, got.EventType, deref(got.Reason), ex.EventType)
				}
				if starts, tells := deps.agents.callCount() > started, len(deps.agents.messages) > told; starts != ex.Starts || tells != ex.Tells {
					t.Errorf("%s: started a run %t, told one %t, want %t and %t", ex.Name, starts, tells, ex.Starts, ex.Tells)
				}
				if ex.Starts {
					call, _ := deps.agents.lastCall()
					checkTemplatePrompt(t, ex.Name, tmpl.Trigger.Prompt, call.initialMessage)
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
		"secret never shown": {"[[secret]]", "x", "must use [[address]] and [[secret]]"},
		"unknown event":      {"event_type: alert.firing\n  alert_over", "event_type: alert.fired\n  alert_over", "no event of alert"},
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
