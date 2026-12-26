package agents

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

func activityZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := usagewindow.ParseZone(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestRunActivity_BucketsAreTheReadersDays(t *testing.T) {
	for _, zone := range []string{"UTC", "Asia/Ho_Chi_Minh", "America/New_York"} {
		loc := activityZone(t, zone)
		now := time.Date(2026, 11, 3, 15, 0, 0, 0, loc)
		got := newRunActivity(usagewindow.For(usagewindow.Period7d, now))
		if got.TimeZone != zone || len(got.Buckets) != 7 {
			t.Fatalf("%s: %s with %d buckets", zone, got.TimeZone, len(got.Buckets))
		}
		for i, b := range got.Buckets {
			if h, m, _ := b.Start.Clock(); h != 0 || m != 0 {
				t.Errorf("%s: bucket %d starts at %v, want midnight there", zone, i, b.Start)
			}
			if i > 0 && !got.Buckets[i-1].End.Equal(b.Start) {
				t.Errorf("%s: bucket %d leaves a gap", zone, i)
			}
		}
		if !got.Buckets[6].End.Equal(now) {
			t.Errorf("%s: the last bucket ends at %v, want now", zone, got.Buckets[6].End)
		}
	}
}

func TestRunActivity_FillSumsBucketsAndAgents(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	a := newRunActivity(usagewindow.For(usagewindow.Period7d, now))
	calm, broken := RunAgentRef{ID: "calm", Name: "Calm"}, RunAgentRef{ID: "broken", Name: "Broken"}
	a.fill([]endedRuns{
		{"calm", 0, RunStateCompleted, 9},
		{"calm", 6, RunStateCompleted, 1},
		{"broken", 6, RunStateFailed, 2},
		{"broken", 6, RunStateBudgetExhausted, 1},
		{"broken", 7, RunStateFailed, 50}, // outside the window
	}, []agentDuration{{calm, 5}, {broken, 7}, {RunAgentRef{ID: "none"}, 0}})

	if want := (RunEnds{Completed: 10, Failed: 2, BudgetExhausted: 1}); a.RunEnds != want {
		t.Errorf("total = %+v, want %+v", a.RunEnds, want)
	}
	if want := (RunEnds{Completed: 1, Failed: 2, BudgetExhausted: 1}); a.Buckets[6].RunEnds != want {
		t.Errorf("today = %+v, want %+v", a.Buckets[6].RunEnds, want)
	}
	want := []AgentActivity{
		{Agent: broken, RunEnds: RunEnds{Failed: 2, BudgetExhausted: 1}, P95Ms: 7, Trend: []int64{0, 0, 0, 0, 0, 0, 3}},
		{Agent: calm, RunEnds: RunEnds{Completed: 10}, P95Ms: 5, Trend: []int64{9, 0, 0, 0, 0, 0, 1}},
	}
	if !reflect.DeepEqual(a.Agents, want) || a.AgentsTotal != 2 {
		t.Errorf("agents = %+v of %d, want the one with failures first", a.Agents, a.AgentsTotal)
	}
}

func TestRunActivity_NamesABoundedNumberOfAgents(t *testing.T) {
	a := newRunActivity(usagewindow.For(usagewindow.Period24h, time.Now()))
	var rows []endedRuns
	var agents []agentDuration
	for i := range activityAgents + 5 {
		id := strings.Repeat("x", i+1)
		rows = append(rows, endedRuns{id, 0, RunStateCompleted, 1})
		agents = append(agents, agentDuration{RunAgentRef: RunAgentRef{ID: id}})
	}
	a.fill(rows, agents)
	if len(a.Agents) != activityAgents || a.AgentsTotal != activityAgents+5 {
		t.Errorf("%d agents of %d", len(a.Agents), a.AgentsTotal)
	}
}

func TestNewRunFailures_GroupsByReason(t *testing.T) {
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	x, y := RunAgentRef{ID: "x", Name: "X"}, RunAgentRef{ID: "y", Name: "Y"}
	got := newRunFailures(at.Add(-time.Hour), at, []failedRuns{
		{events.RunErrorOutOfMemory, x, 1, at.Add(-time.Minute)},
		{events.RunErrorAgentError, x, 2, at},
		{events.RunErrorOutOfMemory, y, 4, at.Add(-time.Hour)},
	})
	want := []FailureReason{
		{Error: events.RunErrorOutOfMemory, Count: 5, LastAt: at.Add(-time.Minute), Agents: []AgentCount{{y, 4}, {x, 1}}, AgentsTotal: 2},
		{Error: events.RunErrorAgentError, Count: 2, LastAt: at, Agents: []AgentCount{{x, 2}}, AgentsTotal: 1},
	}
	if !reflect.DeepEqual(got.Reasons, want) || got.Total != 7 || got.Capped {
		t.Errorf("failures = %+v, want %+v", got, want)
	}
	if full := newRunFailures(at, at, []failedRuns{{events.RunErrorAgentError, x, failuresRead, at}}); !full.Capped {
		t.Error("a full read does not say that there may be more")
	}
}

// Both reads take the scope of the run list, so no figure counts a run the caller may not open.
func TestRunActivityAndFailures_TakeTheScopeOfTheList(t *testing.T) {
	want := RunScope{AgentTypeIDs: []string{"at-auto", "at-del"}, Vis: RunVisibility{Subject: "alice"}, Own: true}
	for name, read := range map[string]func(context.Context, *RunService) error{
		"activity": func(ctx context.Context, s *RunService) error {
			_, err := s.RunActivity(ctx, usagewindow.Period7d, time.Now())
			return err
		},
		"failures": func(ctx context.Context, s *RunService) error {
			_, err := s.RunFailures(ctx, usagewindow.Period7d, time.Now())
			return err
		},
	} {
		f, repo, _, _ := newTestServiceWithEval(t, auditorEval)
		seedAgentType(t, repo, AgentType{ID: "at-auto", TenantID: "t1", Slug: "helper"})
		seedDelegatedAgentType(t, repo, "at-del", "t1", "reviewer")
		seedAgentType(t, repo, AgentType{ID: "at-other", TenantID: "t2", Slug: "elsewhere"})
		if err := read(withRunCallerCtx(context.Background(), "t1", "alice"), f.run); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		slices.Sort(repo.statsScope.AgentTypeIDs)
		if !reflect.DeepEqual(repo.statsScope, want) {
			t.Errorf("%s: scope = %+v, want %+v", name, repo.statsScope, want)
		}
	}
}

func TestHandleRunActivityAndFailures(t *testing.T) {
	for _, tc := range []struct {
		query string
		err   error
		want  int
	}{
		{"", nil, http.StatusOK},
		{"?period=90d&time_zone=Asia/Tokyo", nil, http.StatusOK},
		{"?period=1y", nil, http.StatusBadRequest},
		{"?time_zone=Mars/Olympus", nil, http.StatusBadRequest},
		{"?period=24h", errors.New("connection reset"), http.StatusInternalServerError},
	} {
		c, repo, _, _ := newTestControllerWithEval(t, auditorEval)
		repo.activityErr = tc.err
		for path, handle := range map[string]http.HandlerFunc{"activity": c.handleRunActivity, "failures": c.handleRunFailures} {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/runs/"+path+tc.query, nil)
			w := httptest.NewRecorder()
			handle(w, req.WithContext(withRunCallerCtx(req.Context(), "t1", "alice")))
			if w.Code != tc.want {
				t.Errorf("%s%s: %d %s, want %d", path, tc.query, w.Code, w.Body.String(), tc.want)
			}
		}
	}
}

func TestParseRunFilters_EndedAndError(t *testing.T) {
	q := func(raw string) (RunListQuery, bool) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/runs?"+raw, nil)
		p, _, apiErr := parseRunFilters(req.URL.Query())
		return p, apiErr == nil
	}
	p, ok := q("ended_after=2026-12-01T00:00:00Z&ended_before=2026-12-02T00:00:00Z&error=" + events.RunErrorOutOfMemory)
	if !ok || p.Error != events.RunErrorOutOfMemory || p.EndedAfter.Day() != 1 || p.EndedBefore.Day() != 2 {
		t.Errorf("filters = %+v, %v", p, ok)
	}
	for _, bad := range []string{"ended_after=today", "ended_before=2026", "error=bad+luck"} {
		if _, ok := q(bad); ok {
			t.Errorf("%s was accepted", bad)
		}
	}
	// A run at work has not ended, and one that ended when the window closes is of the next.
	end := p.EndedBefore
	for _, tc := range []struct {
		ended *time.Time
		want  bool
	}{{nil, false}, {new(p.EndedAfter), true}, {new(end.Add(-time.Second)), true}, {&end, false}} {
		if got := (RunListQuery{EndedAfter: p.EndedAfter, EndedBefore: end}).matchesRun(&Run{CompletedAt: tc.ended}); got != tc.want {
			t.Errorf("a run that ended at %v matches: %v, want %v", tc.ended, got, tc.want)
		}
	}
}
