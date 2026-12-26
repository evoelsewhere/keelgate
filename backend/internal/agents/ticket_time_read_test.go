package agents

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// fakeTicketTimes serves fixed runs, newest first, and records what it was asked.
type fakeTicketTimes struct {
	runs   []timedRun
	hidden bool
	err    error
	scope  RunScope
	ticket string
}

func (f *fakeTicketTimes) ticketTimedRuns(_ context.Context, _ string, scope RunScope, ticket string, limit int) ([]timedRun, bool, error) {
	f.scope, f.ticket = scope, ticket
	return f.runs[:min(limit, len(f.runs))], f.hidden, f.err
}

func TestTicketTime_Request(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:helper:read"}})
	seedAgentType(t, repo, AgentType{ID: "at-auto", TenantID: "t1", Slug: "helper"})
	seedAgentType(t, repo, AgentType{ID: "at-other", TenantID: "t1", Slug: "other"})
	id := uuid.NewString()
	many := make([]timedRun, 0, maxTicketTimeRuns+5)
	for i := range maxTicketTimeRuns + 5 {
		many = append(many, ticketRunAt(strconv.Itoa(i), "build", 10*i, 10*i+10))
	}
	slices.Reverse(many)
	for name, tc := range map[string]struct {
		id     string
		reader fakeTicketTimes
		status int
		runs   int
		capped bool
	}{
		"one run":           {id: id, reader: fakeTicketTimes{runs: many[:1], hidden: true}, status: http.StatusOK, runs: 1},
		"more than the cap": {id: id, reader: fakeTicketTimes{runs: many}, status: http.StatusOK, runs: maxTicketTimeRuns, capped: true},
		"none to read":      {id: id, reader: fakeTicketTimes{hidden: true}, status: http.StatusNotFound},
		"no id of a ticket": {id: "x\x00", status: http.StatusNotFound},
		"database down":     {id: id, reader: fakeTicketTimes{err: errors.New("database down")}, status: http.StatusInternalServerError},
	} {
		reader := tc.reader
		svc.run.SetTicketTimes(&reader)
		c := &Controller{runs: svc.run, logger: logging.NewLoggerWithOutput(io.Discard)}
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(patCtx("t1"), http.MethodGet, "/api/v1/runs/tickets/x/time", nil)
		r.SetPathValue("id", tc.id)
		c.handleTicketTime(w, r)
		if w.Code != tc.status {
			t.Errorf("%s: %d %s, want %d", name, w.Code, w.Body, tc.status)
			continue
		}
		if reader.ticket != "" && (!slices.Equal(reader.scope.AgentTypeIDs, []string{"at-auto"}) || reader.scope.Vis.Subject != "bob") {
			t.Errorf("%s: scope = %+v, want the run list's scope", name, reader.scope)
		}
		if tc.status != http.StatusOK {
			continue
		}
		var got TicketTime
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.TicketID != tc.id || got.Runs != tc.runs || got.Capped != tc.capped || got.OthersHidden != tc.reader.hidden || got.WallMs != int64(tc.runs)*600_000 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
