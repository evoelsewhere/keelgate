package github

import (
	"reflect"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

func TestTicket(t *testing.T) {
	a := &githubAdapter{}
	const repo = `"repository":{"html_url":"https://github.com/O/R"}`
	const body = `"number":7,"title":"Retry","html_url":"https://github.com/o/r/issues/7","updated_at":"2026-12-01T10:00:00Z","labels":[{"name":"stage:build"},{"name":"bug"}]`
	r := Repo{Host: "github.com", Owner: "o", Name: "r"}
	issue, _ := r.Issue("7")
	pr, _ := r.PullRequest("7")
	for name, tc := range map[string]struct {
		event, doc     string
		object         integrations.Object
		added, removed string
		hears          bool
	}{
		"labeled issue":           {"issues", `{"action":"labeled","label":{"name":"stage:build"},"issue":{` + body + `},` + repo + `}`, issue, "stage:build", "", true},
		"unlabeled pull request":  {"pull_request", `{"action":"unlabeled","label":{"name":"stage:qa"},"pull_request":{` + body + `},` + repo + `}`, pr, "", "stage:qa", true},
		"comment on an issue":     {"issue_comment", `{"action":"created","issue":{` + body + `},` + repo + `}`, issue, "", "", false},
		"comment on a pull":       {"issue_comment", `{"action":"created","issue":{"pull_request":{"html_url":"x"},` + body + `},` + repo + `}`, pr, "", "", false},
		"review":                  {"pull_request_review", `{"action":"submitted","pull_request":{` + body + `},` + repo + `}`, pr, "", "", false},
		"issue edited, no change": {"issues", `{"action":"edited","issue":{` + body + `},` + repo + `}`, issue, "", "", true},
	} {
		got, ok := a.Ticket(tc.event, decodeBody([]byte(tc.doc)))
		want := integrations.Ticket{
			Object: tc.object, Title: "Retry", URL: "https://github.com/o/r/issues/7", Labels: []string{"stage:build", "bug"},
			Added: tc.added, Removed: tc.removed, UpdatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), HearsLabels: tc.hears,
		}
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: ticket = %+v, %v, want %+v", name, got, ok, want)
		}
	}
	for name, tc := range map[string]struct{ event, doc string }{
		"another event":       {"push", `{"issue":{` + body + `},` + repo + `}`},
		"no labels said":      {"issues", `{"issue":{"number":7,"updated_at":"2026-12-01T10:00:00Z"},` + repo + `}`},
		"no time of a change": {"issues", `{"issue":{"number":7,"labels":[]},` + repo + `}`},
		"no repository":       {"issues", `{"issue":{` + body + `}}`},
	} {
		if got, ok := a.Ticket(tc.event, decodeBody([]byte(tc.doc))); ok {
			t.Errorf("%s: ticket = %+v, want none", name, got)
		}
	}
}
