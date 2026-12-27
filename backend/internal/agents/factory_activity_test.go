package agents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// testFactory is build, check, review and merge, with a reviewer who also decides at the start. The trigger "refused" of its
// flow was never applied.
func testFactory(flow bool) *Factory {
	members := func(names ...string) (out []FactoryMember) {
		for _, name := range names {
			out = append(out, FactoryMember{ID: "id-" + name, Name: name})
		}
		return out
	}
	f := &Factory{ID: "f-1", TenantID: "t1", Agents: members("po", "builder", "tester", "guard"), Triggers: members("new", "to-build", "to-check", "to-review")}
	if flow {
		to := func(id string) []repoimport.FlowLink { return []repoimport.FlowLink{{Step: id}} }
		f.Flow = &repoimport.Flow{
			Starts: []repoimport.FlowStart{{Title: "New", Triggers: []string{"new"}, Next: append(to("decide"), to("build")...)}},
			Steps: []repoimport.FlowStep{
				{ID: "decide", Agents: []string{"po"}, Next: to("build")},
				{ID: "build", Agents: []string{"builder"}, Triggers: []string{"to-build"}, Next: to("check")},
				{ID: "check", Agents: []string{"tester", "guard"}, Triggers: []string{"to-check", "refused"}, Next: to("review")},
				{ID: "review", Agents: []string{"po"}, Triggers: []string{"to-review"}, Next: to("merge")},
				{ID: "merge", Kind: repoimport.StepPerson},
			},
		}
	}
	return f
}

func TestFactoryPlan_StepOf(t *testing.T) {
	flow, plain := newFactoryPlan(testFactory(true)), newFactoryPlan(testFactory(false))
	for name, tc := range map[string]struct {
		plan           factoryPlan
		agent, trigger string
		want           string
	}{
		"the step of the trigger":                {flow, "po", "to-review", "review"},
		"the step the start leads the agent to":  {flow, "po", "new", "decide"},
		"another agent of the same start":        {flow, "builder", "new", "build"},
		"the only step of the agent":             {flow, "tester", "", "check"},
		"a trigger that does not name the agent": {flow, "guard", "to-build", "check"},
		"an agent of several steps by hand":      {flow, "po", "", ""},
		"an agent the factory does not have":     {flow, "other", "to-build", ""},
		"without a flow, the agent":              {plain, "po", "to-review", "po"},
	} {
		if got := tc.plan.stepOf("id-"+tc.agent, "id-"+tc.trigger); got != tc.want {
			t.Errorf("%s: step = %q, want %q", name, got, tc.want)
		}
	}
}

// fakeFactoryRuns serves fixed runs, newest first, and records what it was asked.
type fakeFactoryRuns struct {
	runs   []factoryRun
	err    error
	agents []string
	scope  RunScope
	since  time.Time
	limit  int
}

func (f *fakeFactoryRuns) factoryRuns(_ context.Context, _ string, scope RunScope, agents []string, since time.Time, limit int) ([]factoryRun, error) {
	f.scope, f.agents, f.since, f.limit = scope, agents, since, limit
	return slices.Clone(f.runs[:min(limit, len(f.runs))]), f.err
}

var factoryNow = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// way makes the runs of one ticket from "agent trigger minutes flags", oldest first. h is hidden, o is handed over by the
// agent before it, + is started by the event of the run before it.
func way(ticket string, stops ...string) []factoryRun {
	var out []factoryRun
	for i, stop := range stops {
		var agent, trigger, flags string
		var minutes int
		if _, err := fmt.Sscan(stop, &agent, &trigger, &minutes, &flags); err != nil {
			panic(err)
		}
		at := factoryNow.Add(-24*time.Hour + time.Duration(i)*time.Hour)
		end := at.Add(time.Duration(minutes) * time.Minute)
		r := factoryRun{ID: fmt.Sprintf("%s-%d", ticket, i), Ticket: ticket, AgentID: "id-" + agent, TriggerID: "id-" + trigger, DeliveryID: fmt.Sprintf("%s-d%d", ticket, i),
			CreatedAt: at, StartedAt: &at, CompletedAt: &end, State: RunStateCompleted, HandedOver: strings.Contains(flags, "o"), Readable: !strings.Contains(flags, "h")}
		if strings.Contains(flags, "+") {
			r.DeliveryID = out[len(out)-1].DeliveryID
		}
		out = append(out, r)
	}
	return out
}

func readFigures(t *testing.T, f *Factory, tickets ...[]factoryRun) FactoryActivity {
	t.Helper()
	svc, _, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:read"}})
	runs := slices.Concat(tickets...)
	slices.SortStableFunc(runs, func(a, b factoryRun) int { return b.CreatedAt.Compare(a.CreatedAt) })
	svc.run.SetFactoryRuns(&fakeFactoryRuns{runs: runs})
	svc.run.SetTickets(&fakeTickets{}, fakeStages{})
	out, err := svc.run.FactoryActivity(patCtx("t1"), f, factoryNow)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// lines is each step as "id runs, back, median".
func factoryLines(steps []FactoryStep) []string {
	var out []string
	for _, s := range steps {
		back, median := "-", "-"
		if s.SentBack != nil {
			back = fmt.Sprint(*s.SentBack)
		}
		if s.MedianMs != nil {
			median = (time.Duration(*s.MedianMs) * time.Millisecond).String()
		}
		out = append(out, fmt.Sprintf("%s %d, %s, %s", s.Step, s.Runs, back, median))
	}
	return out
}

func TestFactoryActivity_Figures(t *testing.T) {
	out := readFigures(t, testFactory(true),
		// Two checks side by side are one visit, so one return.
		way("a", "po new 10 -", "builder to-build 30 o", "tester to-check 5 o", "guard to-check 7 o+", "builder to-build 40 o", "tester to-check 9 o"),
		// The checker sent it back, but a run the caller may not read stands between.
		way("b", "tester to-check 20 -", "guard to-check 1 h", "builder to-build 50 o"),
		// Started by hand: at which of its two steps nobody knows.
		way("c", "po none 3 -"),
	)
	want := []string{"decide 1, -, 10m0s", "build 3, 0, 40m0s", "check 4, 1, 8m0s", "review 0, 0, -", "merge 0, 0, -", " 1, -, 3m0s"}
	if got := factoryLines(out.Steps); !slices.Equal(got, want) {
		t.Errorf("steps = %q, want %q", got, want)
	}
	if out.Runs != 9 || !out.OthersHidden || out.Capped || len(out.Handovers) != 0 {
		t.Errorf("activity = %+v, want 9 runs, others hidden, and no handovers where a flow says them", out)
	}
}

func TestFactoryActivity_Handovers(t *testing.T) {
	out := readFigures(t, testFactory(false),
		way("a", "builder new 1 -", "tester to-check 1 o", "guard to-check 1 o+", "po to-review 1 o"),
		// A person's comment starts the tester: nobody handed anything over.
		way("b", "builder new 1 -", "tester to-check 1 -"),
		// What stands around a hidden run is not joined.
		way("c", "builder new 1 -", "guard to-check 1 oh", "po to-review 1 o"),
		way("d", "tester to-check 1 -", "builder to-build 1 o"),
	)
	var got []string
	for _, h := range out.Handovers {
		got = append(got, fmt.Sprintf("%s>%s %d", h.From, h.To, h.Runs))
	}
	if want := []string{"builder>guard 1", "builder>tester 1", "guard>po 1", "tester>builder 1", "tester>po 1"}; !slices.Equal(got, want) {
		t.Errorf("handovers = %q, want %q", got, want)
	}
	if got := factoryLines(out.Steps)[0]; got != "po 1, -, 1m0s" && got != "po 2, -, 1m0s" {
		t.Errorf("first step = %q, want the agent po, without returns", got)
	}
}

func TestFactoryActivity_Tickets(t *testing.T) {
	svc, _, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:read"}})
	run := func(ticket, id, agent, trigger string, state RunState, hidden bool) ticketRun {
		return ticketRun{Ticket: ticket, TriggerID: "id-" + trigger, Readable: !hidden,
			TicketRun: TicketRun{ID: id, State: state, Agent: RunAgentRef{ID: "id-" + agent, Name: agent}}}
	}
	reader := &fakeTickets{
		places: []ticketPlace{{ID: "asks"}, {ID: "rests"}, {ID: "gone"}},
		runs: []ticketRun{
			run("asks", "r1", "builder", "to-build", RunStateCompleted, false),
			run("asks", "r2", "tester", "to-check", RunStateIdle, false),
			run("rests", "r3", "po", "to-review", RunStateCompleted, false),
			run("rests", "r4", "guard", "to-check", RunStateActive, true),
			// An agent of another factory works on the ticket too. That is not this factory's to tell.
			run("rests", "r5", "other", "x", RunStateActive, false),
		},
	}
	svc.run.SetFactoryRuns(&fakeFactoryRuns{})
	svc.run.SetTickets(reader, fakeStages{})
	out, err := svc.run.FactoryActivity(patCtx("t1"), testFactory(true), factoryNow)
	if err != nil || len(out.Tickets) != 2 {
		t.Fatalf("activity = %+v, %v, want 2 tickets", out, err)
	}
	asks, rests := out.Tickets[0], out.Tickets[1]
	if asks.Group != TicketWaiting || asks.Step != "check" || len(asks.Path) != 2 || asks.Path[0].Step != "build" || asks.OthersHidden {
		t.Errorf("first ticket = %+v, want it to wait at check after build", asks)
	}
	if rests.Group != TicketResting || rests.Step != "review" || rests.Runs != 1 || !rests.OthersHidden {
		t.Errorf("second ticket = %+v, want it last at review with others hidden", rests)
	}
	if want := []string{"id-po", "id-builder", "id-tester", "id-guard"}; !slices.Equal(reader.scope.OnlyAgentTypeIDs, want) || !reader.filter.AnyChain ||
		!reader.filter.Since.Equal(factoryNow.Add(-factoryTicketsWindow)) || reader.limit != maxFactoryTickets+1 {
		t.Errorf("asked for %+v, %+v, limit %d", reader.scope, reader.filter, reader.limit)
	}
}

// Many runs and tickets are cut, and the answer says so.
func TestFactoryActivity_Bounds(t *testing.T) {
	svc, _, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:read"}})
	runs, tickets := &fakeFactoryRuns{}, &fakeTickets{}
	for i := range maxFactoryRuns + 1 {
		runs.runs = append(runs.runs, factoryRun{ID: fmt.Sprint(i), Ticket: fmt.Sprint(i), AgentID: "id-builder", Readable: true})
	}
	for i := range maxFactoryTickets + 1 {
		id := fmt.Sprint("t", i)
		tickets.places = append(tickets.places, ticketPlace{ID: id})
		for range maxFactoryStops + 5 {
			tickets.runs = append(tickets.runs, ticketRun{Ticket: id, Readable: true, TicketRun: TicketRun{State: RunStateCompleted, Agent: RunAgentRef{ID: "id-builder"}}})
		}
	}
	svc.run.SetFactoryRuns(runs)
	svc.run.SetTickets(tickets, fakeStages{})
	out, err := svc.run.FactoryActivity(patCtx("t1"), testFactory(true), factoryNow)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Capped || out.Runs != maxFactoryRuns || !out.TicketsCapped || len(out.Tickets) != maxFactoryTickets || len(out.Tickets[0].Path) != maxFactoryStops || out.Tickets[0].Runs != maxFactoryStops+5 {
		t.Errorf("capped %v with %d runs, tickets capped %v with %d", out.Capped, out.Runs, out.TicketsCapped, len(out.Tickets))
	}
	if !runs.since.Equal(factoryNow.Add(-factoryFiguresWindow)) || runs.limit != maxFactoryRuns+1 {
		t.Errorf("asked since %v, limit %d", runs.since, runs.limit)
	}
}

func TestFactoryActivity_Request(t *testing.T) {
	for name, tc := range map[string]struct {
		under, tenant, id string
		err               error
		status            int
	}{
		"its tenant":      {"factories", "t1", "imp-1", nil, http.StatusOK},
		"the import":      {"repository-imports", "t1", "imp-1", nil, http.StatusOK},
		"another tenant":  {"factories", "t2", "imp-1", nil, http.StatusNotFound},
		"another factory": {"factories", "t1", "imp-9", nil, http.StatusNotFound},
		"a database down": {"factories", "t1", "imp-1", errors.New("database down"), http.StatusInternalServerError},
	} {
		svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:builder:read"}})
		seedAgentType(t, repo, AgentType{ID: "id-builder", TenantID: "t1", Slug: "builder"})
		seedAgentType(t, repo, AgentType{ID: "id-po", TenantID: "t1", Slug: "po"})
		runs := &fakeFactoryRuns{err: tc.err}
		svc.run.SetFactoryRuns(runs)
		svc.run.SetTickets(&fakeTickets{}, fakeStages{})
		factories := NewFactoryService(&memFactories{
			imports: []RepositoryImport{{ID: "imp-1", TenantID: "t1", Name: "Desk"}},
			agents:  []memberAgent{{"id-builder", "builder", "imp-1"}},
		}, NewAuthz(coversEvaluator{granted: []string{"factories:imp-1:read"}}), lockedTenants{}, func() {})
		c := &Controller{runs: svc.run, repositoryImports: &RepositoryImportService{}, factories: factories, logger: logging.NewLoggerWithOutput(io.Discard)}
		mux := api.NewMux(t.Context(), c.logger)
		c.bootRepositoryImports(mux)
		c.bootFactories(mux)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(patCtx(tc.tenant), http.MethodGet, "/api/v1/"+tc.under+"/"+tc.id+"/activity", nil))
		if w.Code != tc.status {
			t.Errorf("%s: %d %s, want %d", name, w.Code, w.Body, tc.status)
		}
		if tc.status != http.StatusOK {
			continue
		}
		if !strings.Contains(w.Body.String(), `"tickets":[]`) || !strings.Contains(w.Body.String(), `"handovers":[]`) {
			t.Errorf("%s: body = %s, want empty lists", name, w.Body)
		}
		if !slices.Equal(runs.scope.AgentTypeIDs, []string{"id-builder"}) || runs.scope.Vis.Subject != "bob" {
			t.Errorf("%s: scope = %+v, want the run list's scope", name, runs.scope)
		}
	}
}
