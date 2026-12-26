package triggers

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// fieldPathCases is the table that the console's field-path.test.ts reads too,
// so that both sides accept, refuse and read the same names.
type fieldPathCases struct {
	Document json.RawMessage
	Valid    []struct{ Path, Value string }
	Invalid  []string
	Keys     []struct {
		Key     string
		Segment *string
	}
	Templates []struct {
		Text string
		Keys []string
	}
}

func readFieldPathCases(t *testing.T) fieldPathCases {
	t.Helper()
	raw, err := os.ReadFile("testdata/field_paths.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases fieldPathCases
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func TestFieldPath_Cases(t *testing.T) {
	cases := readFieldPathCases(t)
	doc := decodeBody(cases.Document)
	for _, c := range cases.Valid {
		if !fieldKeyPattern.MatchString(c.Path) {
			t.Errorf("%s is refused", c.Path)
		}
		if got := resolvePath(doc, c.Path); got != c.Value {
			t.Errorf("%s = %q, want %q", c.Path, got, c.Value)
		}
	}
	for _, path := range cases.Invalid {
		if fieldKeyPattern.MatchString(path) {
			t.Errorf("%q is accepted", path)
		}
	}
	for _, c := range cases.Keys {
		segment, ok := integrations.PathSegment(c.Key)
		if ok != (c.Segment != nil) || (ok && segment != *c.Segment) {
			t.Errorf("PathSegment(%q) = %s, %v, want %v", c.Key, segment, ok, deref(c.Segment))
		}
		if ok && !fieldKeyPattern.MatchString("labels."+segment) {
			t.Errorf("the segment of %q is no path", c.Key)
		}
	}
	for _, c := range cases.Templates {
		if got := placeholderKeys(c.Text); !slices.Equal(got, c.Keys) && len(got)+len(c.Keys) > 0 {
			t.Errorf("placeholders of %s = %q, want %q", c.Text, got, c.Keys)
		}
	}
}

// A schedule's prompt can hold the syntax of another template language. What
// was plain text there stays plain text.
func TestRenderTemplate_KeepsTextThatNamesNoValue(t *testing.T) {
	fields := map[string]string{"var.date": "2026-12-27", "var.my-key": "v"}
	for tmpl, want := range map[string]string{
		"On {{ var.date }}{{ var.unknown }}":              "On 2026-12-27",
		"Set {{ web-app }} and {{ \"a b\" }} in the file": "Set {{ web-app }} and {{ \"a b\" }} in the file",
		"{{ var.my-key }}":                                "v",
	} {
		if got := renderTemplate(tmpl, fields); got != want {
			t.Errorf("renderTemplate(%q) = %q, want %q", tmpl, got, want)
		}
	}
}

// An EventBridge event is typed by detail-type and named by fields with dashes.
// A trigger on it reads them in its condition, its keys and its prompt.
func TestIngest_FieldsWithADashOrADot(t *testing.T) {
	svc, deps := newTestService(t)
	src, err := createGeneric(t, deps.sources, map[string]any{
		"verification": map[string]any{"method": genericBearer},
		"event_type":   map[string]any{"path": "detail-type"},
	}, "")
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	const eventType = "CodeBuild Build State Change"
	_, err = deps.triggers.CreateTrigger(t.Context(), testTenant, nil, CreateTriggerRequest{
		Name: "builds", SourceID: src.ID, EventType: eventType, AgentTypeID: "at-1",
		MatchCondition: map[string][]string{"detail.build-status": {"FAILED"}, `detail."incident.status"`: {"triage"}},
		PromptTemplate: `Look at {{ detail.project-name }}, now {{ detail."incident.status" }}.`,
	})
	if err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	send := func(status string) {
		t.Helper()
		body := []byte(`{"detail-type":"` + eventType + `","detail":{"project-name":"checkout","build-status":"` + status + `","incident.status":"triage"}}`)
		out, err := svc.Ingest(t.Context(), src.ID, http.Header{"Authorization": {"Bearer " + src.Secret}}, body)
		if err != nil || out.Outcome != IngestAccepted {
			t.Fatalf("Ingest = %v, %v", out.Outcome, err)
		}
		drainPending(t, svc, deps.repo)
	}
	send("SUCCEEDED")
	if n := deps.agents.callCount(); n != 0 {
		t.Fatalf("%d runs for a build the condition excludes, want 0", n)
	}
	send("FAILED")
	if n := deps.agents.callCount(); n != 1 {
		t.Fatalf("%d runs for the failed build, want 1", n)
	}
	call, _ := deps.agents.lastCall()
	prompt := call.initialMessage
	for _, want := range []string{`"detail.project-name": "checkout"`, `"detail.\"incident.status\"": "triage"`} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the prompt lacks %s:\n%s", want, prompt)
		}
	}
}
