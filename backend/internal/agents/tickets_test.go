package agents

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// fakeTickets serves a fixed page and records what it was asked.
type fakeTickets struct {
	places []ticketPlace
	runs   []ticketRun
	err    error
	scope  RunScope
	filter ticketFilter
	limit  int
}

func (f *fakeTickets) ticketPage(_ context.Context, _ string, scope RunScope, filter ticketFilter, _ *ticketPlace, limit int) ([]ticketPlace, error) {
	f.scope, f.filter, f.limit = scope, filter, limit
	return f.places, f.err
}

func (f *fakeTickets) ticketRuns(context.Context, string, RunScope, []string) ([]ticketRun, error) {
	return f.runs, f.err
}

func (f *fakeTickets) ticketObjects(context.Context, string, []string) ([]ticketObject, error) {
	return nil, f.err
}

func TestTickets_Request(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:helper:read"}})
	seedAgentType(t, repo, AgentType{ID: "at-auto", TenantID: "t1", Slug: "helper"})
	seedAgentType(t, repo, AgentType{ID: "at-other", TenantID: "t1", Slug: "other"})
	for name, tc := range map[string]struct {
		query  string
		err    error
		stages fakeStages
		status int
		limit  int
	}{
		"first page":       {status: http.StatusOK, limit: defaultRunsLimit + 1},
		"above the limit":  {query: "?limit=1000", status: http.StatusOK, limit: maxRunsLimit + 1},
		"no number":        {query: "?limit=x", status: http.StatusBadRequest},
		"not our cursor":   {query: "?cursor=abc", status: http.StatusBadRequest},
		"database down":    {err: errors.New("database down"), status: http.StatusInternalServerError, limit: defaultRunsLimit + 1},
		"prefix not known": {stages: fakeStages{err: errors.New("database down")}, status: http.StatusInternalServerError},
	} {
		reader := &fakeTickets{err: tc.err}
		svc.run.SetTickets(reader, tc.stages)
		c := &Controller{runs: svc.run, logger: logging.NewLoggerWithOutput(io.Discard)}
		w := httptest.NewRecorder()
		c.handleTickets(w, httptest.NewRequestWithContext(patCtx("t1"), http.MethodGet, "/api/v1/runs/tickets"+tc.query, nil))
		if w.Code != tc.status || reader.limit != tc.limit {
			t.Errorf("%s: %d %s with limit %d, want %d with %d", name, w.Code, w.Body, reader.limit, tc.status, tc.limit)
		}
		if tc.status == http.StatusOK && !strings.Contains(w.Body.String(), `"tickets":[]`) {
			t.Errorf("%s: body = %s, want an empty list", name, w.Body)
		}
		if reader.limit != 0 && (len(reader.scope.AgentTypeIDs) != 1 || reader.scope.AgentTypeIDs[0] != "at-auto" || reader.scope.Vis.Subject != "bob") {
			t.Errorf("%s: scope = %+v, want the run list's scope", name, reader.scope)
		}
	}
}

// A ticket that joined another one between the reads is left out, and nothing breaks.
func TestTickets_GoneBetweenReads(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:read"}})
	seedAgentType(t, repo, AgentType{ID: "at-auto", TenantID: "t1", Slug: "helper"})
	svc.run.SetTickets(&fakeTickets{
		places: []ticketPlace{{ID: "gone"}, {ID: "there"}},
		runs:   []ticketRun{{Ticket: "there", Readable: true, TicketRun: TicketRun{ID: "r1", State: RunStateCompleted}}},
	}, fakeStages{})
	page, err := svc.run.Tickets(patCtx("t1"), nil, 10)
	if err != nil || len(page.Tickets) != 1 || page.Tickets[0].ID != "there" {
		t.Errorf("page = %+v, %v, want the ticket that is there", page, err)
	}
}

func TestStageOf(t *testing.T) {
	early, late := time.Unix(100, 0), time.Unix(200, 0)
	for name, tc := range map[string]struct {
		labels []ticketLabel
		want   string
	}{
		"none":                       {[]ticketLabel{{Name: "bug"}, {Name: "stage:"}}, ""},
		"one":                        {[]ticketLabel{{Name: "bug"}, {Name: "stage:spec"}}, "spec"},
		"the one set last":           {[]ticketLabel{{Name: "stage:b", Since: &late}, {Name: "stage:a", Since: &early}}, "b"},
		"a known time before no one": {[]ticketLabel{{Name: "stage:a"}, {Name: "stage:b", Since: &early}, {Name: "stage:c"}}, "b"},
	} {
		got := stageOf(tc.labels, "stage:")
		if (got == nil) != (tc.want == "") || got != nil && got.Name != tc.want {
			t.Errorf("%s: stage = %+v, want %q", name, got, tc.want)
		}
	}
}

func TestTicketCursor(t *testing.T) {
	want := ticketPlace{Group: 2, At: time.Date(2026, 12, 1, 10, 0, 0, 123456000, time.UTC), ID: "t"}
	raw, err := want.encode()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := decodeTicketCursor(raw); err != nil || *got != want {
		t.Errorf("cursor = %+v, %v, want %+v", got, err, want)
	}
	beyond := ticketPlace{Group: 1 << 40, ID: "t"}
	if raw, err = beyond.encode(); err != nil {
		t.Fatal(err)
	}
	if got, err := decodeTicketCursor(raw); !errors.Is(err, ErrInvalidRunCursor) {
		t.Errorf("cursor of no group = %+v, %v, want it refused", got, err)
	}
	if got, err := decodeTicketCursor(""); err != nil || got != nil {
		t.Errorf("empty cursor = %+v, %v", got, err)
	}
}
