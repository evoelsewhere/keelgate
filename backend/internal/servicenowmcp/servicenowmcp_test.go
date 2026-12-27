package servicenowmcp

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	servicenowclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/servicenow"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const (
	incidentID = "9d385017c611228701d22104cc95c371"
	instance   = "example.service-now.com"
)

// fakeInstance is one ServiceNow with one incident. Like the real one, it
// leaves out a field its user may not write and answers 200.
type fakeInstance struct {
	mu       sync.Mutex
	incident map[string]string
	readOnly []string
	// breaks stores texts with the line breaks of ServiceNow.
	breaks  bool
	signIns int
	// expired makes the next call with a token fail as if the token had ended.
	expired bool
	calls   []string
	patches []map[string]string
}

func (f *fakeInstance) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.RequestURI())
	if r.URL.Path == "/oauth_token.do" {
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_id") != "client-1" || r.Form.Get("client_secret") != "a-placeholder" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.signIns++
		_, _ = fmt.Fprintf(w, `{"access_token":"access-%d","token_type":"Bearer","expires_in":1799}`, f.signIns)
		return
	}
	if f.expired || r.Header.Get("Authorization") != fmt.Sprintf("Bearer access-%d", f.signIns) {
		f.expired = false
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	q := r.URL.Query()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/now/table/incident":
		if by := q.Get("sysparm_query"); by != "number="+f.incident["number"] && by != "sys_id="+incidentID {
			_, _ = io.WriteString(w, `{"result":[]}`)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": []any{f.shown(q.Get("sysparm_fields"))}})
	case r.Method == http.MethodPatch && r.URL.Path == "/api/now/table/incident/"+incidentID:
		var set map[string]string
		_ = json.NewDecoder(r.Body).Decode(&set)
		f.patches = append(f.patches, set)
		for field, value := range set {
			if slices.Contains(f.readOnly, field) {
				continue
			}
			if field == "work_notes" {
				value = "2027-01-04 10:00:00 - Agent (Work notes)\r\n" + strings.ReplaceAll(value, "\n", "\r\n") + "\r\n\r\n" + f.incident[field]
			}
			if f.breaks {
				value = strings.ReplaceAll(value, "\n", "\r\n")
			}
			f.incident[field] = value
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": f.shown(q.Get("sysparm_fields"))})
	default:
		w.WriteHeader(http.StatusForbidden)
	}
}

func (f *fakeInstance) shown(fields string) map[string]string {
	out := map[string]string{}
	for field := range strings.SplitSeq(fields, ",") {
		if value, ok := f.incident[field]; ok {
			out[field] = value
		}
	}
	return out
}

// gateway adds the headers the tool gateway sends for an integration.
type gateway map[string]string

func (g gateway) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for name, value := range g {
		r.Header.Set(name, value)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func login() gateway {
	return gateway{"Authorization": "Bearer a-placeholder", "X-ServiceNow-Instance": instance, "X-ServiceNow-Client-Id": "client-1"}
}

func newServer(t *testing.T) (string, *fakeInstance) {
	t.Helper()
	f := &fakeInstance{incident: map[string]string{
		"sys_id": incidentID, "number": "INC0010023", "state": "New", "short_description": "Checkout shows an error",
		"assignment_group": "", "assigned_to": "", "work_notes": "", "close_code": "",
	}}
	api := httptest.NewServer(f)
	t.Cleanup(api.Close)
	logger := logging.NewLoggerWithOutput(io.Discard)
	client := servicenowclient.NewClientWith(httpclient.New("test", logger, 5*time.Second), func(host string) string {
		if host != instance {
			t.Errorf("asked %q", host)
		}
		return api.URL
	})
	ts := httptest.NewServer(NewController(NewServer(client), logger).Handler())
	t.Cleanup(ts.Close)
	return ts.URL + route, f
}

// call opens a session as the tool gateway does and calls one tool. It returns
// the structured answer, or the text of a refusal.
func call(t *testing.T, endpoint string, headers gateway, tool string, args map[string]any) (map[string]any, string) {
	t.Helper()
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &sdk.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &http.Client{Transport: headers}}, nil)
	if err != nil {
		return nil, err.Error()
	}
	defer func() { _ = session.Close() }()
	got, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return nil, err.Error()
	}
	if got.IsError {
		return nil, got.Content[0].(*sdk.TextContent).Text
	}
	out, _ := got.StructuredContent.(map[string]any)
	return out, ""
}

func TestTools(t *testing.T) {
	endpoint, f := newServer(t)
	record := func(more map[string]any) map[string]any {
		out := map[string]any{"table": "incident", "record": "INC0010023"}
		maps.Copy(out, more)
		return out
	}

	got, refused := call(t, endpoint, login(), toolGet, record(nil))
	fields, _ := got["fields"].(map[string]any)
	if refused != "" || fields["short_description"] != "Checkout shows an error" ||
		got["url"] != "https://"+instance+"/nav_to.do?uri=incident.do%3Fsys_id%3D"+incidentID {
		t.Fatalf("%s = %v, %s", toolGet, got, refused)
	}

	note := "Checkout fails since 09:00.\nThe last deployment changed the price service."
	got, refused = call(t, endpoint, login(), toolNote, record(map[string]any{"text": note}))
	if refused != "" || got["confirmed"] != true || got["hint"] != nil {
		t.Errorf("%s = %v, %s", toolNote, got, refused)
	}
	if last := f.patches[len(f.patches)-1]; len(last) != 1 || last["work_notes"] != note {
		t.Errorf("the note was sent as %v", last)
	}

	got, refused = call(t, endpoint, login(), toolState, map[string]any{"table": "incident", "record": incidentID, "state": "In Progress"})
	fields, _ = got["fields"].(map[string]any)
	if refused != "" || fields["state"] != "In Progress" {
		t.Errorf("%s = %v, %s", toolState, got, refused)
	}
	got, refused = call(t, endpoint, login(), toolAssign, record(map[string]any{"group": "Platform"}))
	fields, _ = got["fields"].(map[string]any)
	if refused != "" || fields["assignment_group"] != "Platform" || f.incident["assigned_to"] != "" {
		t.Errorf("%s = %v, %s", toolAssign, got, refused)
	}

	// All of it with one sign-in, and a token that ended early is replaced.
	if f.signIns != 1 {
		t.Errorf("signed in %d times", f.signIns)
	}
	f.expired = true
	if _, refused = call(t, endpoint, login(), toolGet, record(nil)); refused != "" || f.signIns != 2 {
		t.Errorf("after the token ended: %s, signed in %d times", refused, f.signIns)
	}
}

// ServiceNow answers 200 and leaves out what the user may not write. An agent
// must not report that as done.
func TestTools_SayWhatWasNotDone(t *testing.T) {
	endpoint, f := newServer(t)
	f.readOnly = []string{"state", "assignment_group", "work_notes"}
	in := map[string]any{"table": "incident", "record": "INC0010023"}
	with := func(key, value string) map[string]any {
		return map[string]any{"table": in["table"], "record": in["record"], key: value}
	}
	if _, refused := call(t, endpoint, login(), toolState, with("state", "Resolved")); !strings.Contains(refused, `the state is "New"`) {
		t.Errorf("%s answered %q", toolState, refused)
	}
	if _, refused := call(t, endpoint, login(), toolAssign, with("group", "Platform")); !strings.Contains(refused, "assignment_group") {
		t.Errorf("%s answered %q", toolAssign, refused)
	}
	got, refused := call(t, endpoint, login(), toolNote, with("text", "Found it."))
	if refused != "" || got["confirmed"] != false || !strings.Contains(fmt.Sprint(got["hint"]), "Do not add it again") {
		t.Errorf("%s = %v, %q", toolNote, got, refused)
	}
}

// A change made in part names every field: what was set, and what was not.
func TestTools_SayWhatWasDoneInPart(t *testing.T) {
	endpoint, f := newServer(t)
	in := func(more map[string]any) map[string]any {
		maps.Copy(more, map[string]any{"table": "incident", "record": "INC0010023"})
		return more
	}
	const notes = "Rolled back the price service.\nOrders work again."
	resolved := map[string]any{"state": "Resolved", "close_code": "Solved", "close_notes": notes}
	for _, c := range []struct {
		readOnly  []string
		tool      string
		args      map[string]any
		set, not  string
		incidents map[string]string
	}{
		{[]string{"assigned_to"}, toolAssign, map[string]any{"group": "Platform", "person": "Jo Doe"},
			`Set: the assignment_group is "Platform". `, `Not set: the assigned_to is "". `, map[string]string{"assignment_group": "Platform"}},
		{[]string{"state"}, toolState, resolved,
			`Set: the close_code is "Solved", the close_notes is "Rolled back`, `Not set: the state is "New". `, map[string]string{"close_code": "Solved"}},
		{[]string{"close_code", "close_notes"}, toolState, resolved,
			`Set: the state is "Resolved". `, `Not set: the close_code is "", the close_notes is "". `, map[string]string{"state": "Resolved"}},
	} {
		maps.Copy(f.incident, map[string]string{"state": "New", "close_code": "", "close_notes": "", "assignment_group": "", "assigned_to": ""})
		f.readOnly = c.readOnly
		_, refused := call(t, endpoint, login(), c.tool, in(maps.Clone(c.args)))
		if !strings.Contains(refused, "only a part") || !strings.Contains(refused, c.set) || !strings.Contains(refused, c.not) {
			t.Errorf("%s without %v answered %q", c.tool, c.readOnly, refused)
		}
		for field, want := range c.incidents {
			if f.incident[field] != want {
				t.Errorf("%s is %q, want %q", field, f.incident[field], want)
			}
		}
	}

	// All of it set, the answer shows all of it. ServiceNow changes the line breaks of a text.
	f.readOnly = nil
	f.breaks = true
	got, refused := call(t, endpoint, login(), toolState, in(maps.Clone(resolved)))
	fields, _ := got["fields"].(map[string]any)
	if refused != "" || fields["state"] != "Resolved" || fields["close_code"] != "Solved" || !strings.HasPrefix(fmt.Sprint(fields["close_notes"]), "Rolled back") {
		t.Errorf("%s = %v, %q", toolState, got, refused)
	}
}

// A record that is worked on for months has more work notes than other answers have
// bytes. Its note is added once and confirmed, and it is read with the oldest notes cut.
func TestTools_ARecordWithALongHistory(t *testing.T) {
	endpoint, f := newServer(t)
	entry := "2026-12-27 10:00:00 - Monitoring (Work notes)\r\n" + strings.Repeat("checkout p95 is 1.4 s, over the limit of 1 s\r\n", 20) + "\r\n"
	in := func(more map[string]any) map[string]any {
		maps.Copy(more, map[string]any{"table": "incident", "record": "INC0010023"})
		return more
	}
	f.incident["work_notes"] = strings.Repeat(entry, 1200) // 1.1 MiB
	got, refused := call(t, endpoint, login(), toolNote, in(map[string]any{"text": "Found it."}))
	if refused != "" || got["confirmed"] != true {
		t.Errorf("the note is in the record, and the answer is %v, %q", got, refused)
	}
	got, refused = call(t, endpoint, login(), toolGet, in(map[string]any{}))
	fields, _ := got["fields"].(map[string]any)
	if notes := fmt.Sprint(fields["work_notes"]); refused != "" || !strings.Contains(notes, "Found it.") || !strings.Contains(notes, "[cut") || len(notes) > maxField+100 {
		t.Errorf("the record is read as %d bytes of notes, %q", len(notes), refused)
	}

	// Past every bound the note is there all the same, and must not be added again.
	f.incident["work_notes"] = strings.Repeat(entry, 9000) // 8.4 MiB
	before := len(f.patches)
	got, refused = call(t, endpoint, login(), toolNote, in(map[string]any{"text": "Fixed it."}))
	if refused != "" || got["confirmed"] != false || !strings.Contains(fmt.Sprint(got["hint"]), "Do not add it again") || !strings.Contains(fmt.Sprint(got["url"]), incidentID) {
		t.Errorf("the note is in the record, and the answer is %v, %q", got, refused)
	}
	if n := len(f.patches) - before; n != 1 {
		t.Errorf("the note was sent %d times", n)
	}
}

func TestTools_Refuse(t *testing.T) {
	endpoint, f := newServer(t)
	for name, c := range map[string]struct {
		tool string
		args map[string]any
		want string
	}{
		"a table of people":   {toolGet, map[string]any{"table": "sys_user", "record": "INC0010023"}, "table is one of"},
		"a query as a number": {toolGet, map[string]any{"table": "incident", "record": "INC0010023^ORnumber!=1"}, "record is a number"},
		"no text":             {toolNote, map[string]any{"table": "incident", "record": "INC0010023", "text": " "}, "text has 1 to"},
		"a long text":         {toolNote, map[string]any{"table": "incident", "record": "INC0010023", "text": strings.Repeat("a", maxNote+1)}, "text has 1 to"},
		"nobody to assign":    {toolAssign, map[string]any{"table": "incident", "record": "INC0010023"}, "group or person"},
	} {
		if _, refused := call(t, endpoint, login(), c.tool, c.args); !strings.Contains(refused, c.want) {
			t.Errorf("%s: %q, want %q", name, refused, c.want)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("ServiceNow was asked: %v", f.calls)
	}

	if _, refused := call(t, endpoint, login(), toolGet, map[string]any{"table": "incident", "record": "INC0099999"}); !strings.Contains(refused, "may not see it") {
		t.Errorf("an unknown record: %q", refused)
	}
	if _, refused := call(t, endpoint, login(), toolGet, map[string]any{"table": "problem", "record": "PRB0010023"}); !strings.Contains(refused, "403") {
		t.Errorf("a table without the right: %q", refused)
	}
	wrong := login()
	wrong["Authorization"] = "Bearer another-placeholder"
	_, refused := call(t, endpoint, wrong, toolGet, map[string]any{"table": "incident", "record": "INC0010023"})
	if !strings.Contains(refused, "replace the client") || strings.Contains(refused, "another-placeholder") {
		t.Errorf("a wrong client: %q", refused)
	}
}

func TestController_WantsALogin(t *testing.T) {
	endpoint, _ := newServer(t)
	for name, change := range map[string]func(gateway){
		"no secret":           func(g gateway) { g["Authorization"] = "Bearer " },
		"no bearer":           func(g gateway) { g["Authorization"] = "Basic abc" },
		"no instance":         func(g gateway) { g["X-ServiceNow-Instance"] = "" },
		"an internal name":    func(g gateway) { g["X-ServiceNow-Instance"] = "identity" },
		"an address":          func(g gateway) { g["X-ServiceNow-Instance"] = "10.0.0.1" },
		"a path":              func(g gateway) { g["X-ServiceNow-Instance"] = instance + "/x" },
		"no client":           func(g gateway) { g["X-ServiceNow-Client-Id"] = "" },
		"a client with space": func(g gateway) { g["X-ServiceNow-Client-Id"] = "a b" },
	} {
		headers := login()
		change(headers)
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, endpoint, strings.NewReader(`{}`))
		resp, err := headers.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: answered %d", name, resp.StatusCode)
		}
	}
}
