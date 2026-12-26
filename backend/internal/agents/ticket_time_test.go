package agents

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

var clockZero = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

// minute is n minutes after clockZero.
func minute(n int) time.Time { return clockZero.Add(time.Duration(n) * time.Minute) }

func minutePtr(n int) *time.Time { t := minute(n); return &t }

// changed is the changes of a run as pairs of a state and its minute.
func changed(pairs ...any) []stateChange {
	var out []stateChange
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, stateChange{State: pairs[i].(RunState), At: minute(pairs[i+1].(int))})
	}
	return out
}

// inMinutes is queued, starting, working, open without work and unknown.
func inMinutes(p TimeParts) [5]int64 {
	const m = 60_000
	return [5]int64{p.QueuedMs / m, p.StartingMs / m, p.WorkingMs / m, p.OpenIdleMs / m, p.UnknownMs / m}
}

func TestRunSpans(t *testing.T) {
	const now = 100
	for name, tc := range map[string]struct {
		run  timedRun
		want [5]int64
	}{
		"two turns": {timedRun{State: RunStateCompleted, StartedAt: minutePtr(3), CompletedAt: minutePtr(60),
			Changes: changed(RunStateActive, 5, RunStateIdle, 15, RunStateActive, 35, RunStateIdle, 40, RunStateCompleted, 60)}, [5]int64{3, 2, 15, 40, 0}},
		"at work now": {timedRun{State: RunStateActive, StartedAt: minutePtr(1), UpdatedAt: minute(99),
			Changes: changed(RunStateActive, 2)}, [5]int64{1, 1, 98, 0, 0}},
		"in the queue now":    {timedRun{State: RunStatePending, UpdatedAt: minute(50)}, [5]int64{100, 0, 0, 0, 0}},
		"starting now":        {timedRun{State: RunStateStarting, StartedAt: minutePtr(90), UpdatedAt: minute(90)}, [5]int64{90, 10, 0, 0, 0}},
		"failed in the queue": {timedRun{State: RunStateFailed, CompletedAt: minutePtr(7), Changes: changed(RunStateFailed, 7)}, [5]int64{7, 0, 0, 0, 0}},
		"failed start": {timedRun{State: RunStateFailed, StartedAt: minutePtr(4), CompletedAt: minutePtr(6),
			Changes: changed(RunStateFailed, 6)}, [5]int64{4, 2, 0, 0, 0}},
		"terminated at work": {timedRun{State: RunStateTerminated, StartedAt: minutePtr(1), CompletedAt: minutePtr(20),
			Changes: changed(RunStateActive, 2, RunStateTerminated, 20)}, [5]int64{1, 1, 18, 0, 0}},
		"no events": {timedRun{State: RunStateCompleted, StartedAt: minutePtr(5), CompletedAt: minutePtr(30)}, [5]int64{5, 0, 0, 0, 25}},
		"no events, open now": {timedRun{State: RunStateIdle, StartedAt: minutePtr(5), UpdatedAt: minute(70)},
			[5]int64{5, 0, 0, 30, 65}},
		"last change without an event": {timedRun{State: RunStateIdle, StartedAt: minutePtr(1), UpdatedAt: minute(40),
			Changes: changed(RunStateActive, 1)}, [5]int64{1, 0, 39, 60, 0}},
		"no end stored": {timedRun{State: RunStateCompleted, StartedAt: minutePtr(1), UpdatedAt: minute(90),
			Changes: changed(RunStateActive, 1, RunStateCompleted, 10)}, [5]int64{1, 0, 9, 0, 0}},
		"unknown state": {timedRun{State: RunStateCompleted, StartedAt: minutePtr(0), CompletedAt: minutePtr(10),
			Changes: changed(RunStateActive, 0, RunState(""), 4, RunState("paused"), 6)}, [5]int64{0, 0, 10, 0, 0}},
		"clocks that disagree": {timedRun{State: RunStateCompleted, StartedAt: minutePtr(-5), CompletedAt: minutePtr(30),
			Changes: changed(RunStateActive, 10, RunStateIdle, 8, RunStateActive, 20, RunStateCompleted, 31)}, [5]int64{0, 10, 10, 10, 0}},
		"event after the end": {timedRun{State: RunStateCompleted, StartedAt: minutePtr(0), CompletedAt: minutePtr(10),
			Changes: changed(RunStateActive, 0, RunStateIdle, 12)}, [5]int64{0, 0, 10, 0, 0}},
		"end before the creation": {timedRun{State: RunStateFailed, CompletedAt: minutePtr(-9)}, [5]int64{}},
		"created after now":       {timedRun{State: RunStatePending, CreatedAt: minute(now + 5)}, [5]int64{}},
	} {
		if tc.run.CreatedAt.IsZero() {
			tc.run.CreatedAt = clockZero
		}
		spans := tc.run.spans(minute(now))
		var got phaseTimes
		got.add(spans)
		if inMinutes(got.parts()) != tc.want {
			t.Errorf("%s: %v, want %v", name, inMinutes(got.parts()), tc.want)
		}
		at := tc.run.CreatedAt
		for _, s := range spans {
			if !s.From.Equal(at) || !s.To.After(s.From) || s.Phase == phaseNone {
				t.Errorf("%s: span %+v does not follow %v", name, s, at)
			}
			at = s.To
		}
		if !at.Equal(tc.run.end(minute(now))) {
			t.Errorf("%s: the spans end at %v, want the run's end %v", name, at, tc.run.end(minute(now)))
		}
	}
}

// A run with more changes than one read takes says that the rest is not known.
func TestRunSpans_CutChanges(t *testing.T) {
	run := timedRun{State: RunStateCompleted, CreatedAt: clockZero, StartedAt: minutePtr(0), CompletedAt: minutePtr(maxRunStateChanges + 100)}
	for i := range maxRunStateChanges {
		run.Changes = append(run.Changes, stateChange{State: []RunState{RunStateActive, RunStateIdle}[i%2], At: minute(i)})
	}
	var got phaseTimes
	got.add(run.spans(minute(10_000)))
	if want := [5]int64{0, 0, 250, 249, 101}; inMinutes(got.parts()) != want {
		t.Errorf("times = %v, want %v", inMinutes(got.parts()), want)
	}
}

// ticketRunAt is an ended run of an agent that worked from its minute from to its minute to.
func ticketRunAt(id, agent string, from, to int) timedRun {
	return timedRun{ID: id, Agent: RunAgentRef{ID: agent, Slug: agent}, State: RunStateCompleted, CreatedAt: minute(from), StartedAt: minutePtr(from),
		CompletedAt: minutePtr(to), Changes: changed(RunStateActive, from)}
}

func TestTimeOfTicket(t *testing.T) {
	again := func(r timedRun, of string) timedRun { r.RerunOf = of; return r }
	idleFrom := func(r timedRun, n int) timedRun {
		r.Changes = append(r.Changes, stateChange{State: RunStateIdle, At: minute(n)})
		return r
	}
	lost := func(r timedRun) timedRun { r.State = RunStateFailed; return r }
	neverStarted := func(r timedRun) timedRun { r.State, r.StartedAt, r.Changes = RunStateFailed, nil, nil; return r }
	open := ticketRunAt("r2", "build", 100, 0)
	open.State, open.CompletedAt, open.UpdatedAt = RunStateActive, nil, minute(100)

	for name, tc := range map[string]struct {
		runs    []timedRun
		want    [5]int64
		wall    int64
		between int64
		agents  string // agent, runs and times worked
		flags   string
		open    bool
	}{
		"one run": {runs: []timedRun{idleFrom(ticketRunAt("r1", "build", 0, 30), 10)},
			want: [5]int64{0, 0, 10, 20, 0}, wall: 30, agents: "build 1 1"},
		"gaps between runs": {runs: []timedRun{ticketRunAt("r1", "spec", 0, 10), ticketRunAt("r2", "build", 40, 60), ticketRunAt("r3", "check", 65, 70)},
			want: [5]int64{0, 0, 35, 0, 0}, wall: 70, between: 35, agents: "spec 1 1, build 1 1, check 1 1"},
		// 0-30 and 10-20 overlap, 25-50 goes past the first, and 60-70 stands alone.
		"runs that overlap": {runs: []timedRun{ticketRunAt("r1", "a", 0, 30), ticketRunAt("r2", "b", 10, 20), ticketRunAt("r3", "c", 25, 50), ticketRunAt("r4", "d", 60, 70)},
			want: [5]int64{0, 0, 60, 0, 0}, wall: 70, between: 10, agents: "a 1 1, b 1 1, c 1 1, d 1 1"},
		// The first run stays open to 100 while the second works from 40 to 60.
		"work beside a run that is open": {runs: []timedRun{idleFrom(ticketRunAt("r1", "a", 0, 100), 10), ticketRunAt("r2", "b", 40, 60)},
			want: [5]int64{0, 0, 30, 70, 0}, wall: 100, agents: "a 1 1, b 1 1"},
		"still running": {runs: []timedRun{ticketRunAt("r1", "build", 0, 10), open},
			want: [5]int64{0, 0, 110, 0, 0}, wall: 200, between: 90, agents: "build 2 2", open: true},
		"came back": {runs: []timedRun{ticketRunAt("r1", "build", 0, 10), ticketRunAt("r2", "check", 10, 20), ticketRunAt("r3", "build", 20, 30), ticketRunAt("r4", "check", 30, 40), ticketRunAt("r5", "build", 40, 50)},
			want: [5]int64{0, 0, 50, 0, 0}, wall: 50, agents: "build 3 3, check 2 2", flags: "agent_came_back build 3"},
		"run again after a loss is no return": {runs: []timedRun{lost(ticketRunAt("r1", "build", 0, 10)), again(lost(ticketRunAt("r2", "build", 10, 20)), "r1"), again(ticketRunAt("r3", "build", 20, 30), "r2"), ticketRunAt("r4", "build", 30, 40)},
			want: [5]int64{0, 0, 40, 0, 0}, wall: 40, agents: "build 4 2"},
		"run again of a run not counted": {runs: []timedRun{again(ticketRunAt("r2", "build", 0, 10), "hidden")},
			want: [5]int64{0, 0, 10, 0, 0}, wall: 10, agents: "build 1 1"},
		"a run that never started": {runs: []timedRun{neverStarted(ticketRunAt("r1", "build", 0, 10)), again(ticketRunAt("r2", "build", 10, 20), "r1"), neverStarted(ticketRunAt("r3", "build", 20, 25))},
			want: [5]int64{15, 0, 10, 0, 0}, wall: 25, agents: "build 3 1"},
		"mostly between runs": {runs: []timedRun{ticketRunAt("r1", "a", 0, 30), ticketRunAt("r2", "b", 91, 120)},
			want: [5]int64{0, 0, 59, 0, 0}, wall: 120, between: 61, agents: "a 1 1, b 1 1", flags: "mostly_between_runs"},
		"half is not most": {runs: []timedRun{ticketRunAt("r1", "a", 0, 40), ticketRunAt("r2", "b", 120, 160)},
			want: [5]int64{0, 0, 80, 0, 0}, wall: 160, between: 80, agents: "a 1 1, b 1 1"},
		"an hour is not long": {runs: []timedRun{ticketRunAt("r1", "a", 0, 1), ticketRunAt("r2", "b", 61, 62)},
			want: [5]int64{0, 0, 2, 0, 0}, wall: 62, between: 60, agents: "a 1 1, b 1 1"},
	} {
		got := timeOfTicket(tc.runs, minute(200))
		if inMinutes(got.TimeParts) != tc.want || got.WallMs != tc.wall*60_000 || got.BetweenRunsMs != tc.between*60_000 || got.Open != tc.open || got.Runs != len(tc.runs) {
			t.Errorf("%s: %v, wall %d, between %d, open %v, want %v, %d, %d, %v", name, inMinutes(got.TimeParts), got.WallMs/60_000, got.BetweenRunsMs/60_000, got.Open,
				tc.want, tc.wall, tc.between, tc.open)
		}
		if a := agentWords(got.Agents); a != tc.agents {
			t.Errorf("%s: agents = %q, want %q", name, a, tc.agents)
		}
		if f := flagWords(got.Flags); f != tc.flags {
			t.Errorf("%s: flags = %q, want %q", name, f, tc.flags)
		}
	}
}

func agentWords(agents []TicketAgentTime) string {
	var out []string
	for _, a := range agents {
		out = append(out, strings.Join([]string{a.Agent.Slug, strconv.Itoa(a.Runs), strconv.Itoa(a.TimesWorked)}, " "))
	}
	return strings.Join(out, ", ")
}

func flagWords(flags []TicketFlag) string {
	var out []string
	for _, f := range flags {
		words := string(f.Rule)
		if f.Agent != nil {
			words += " " + f.Agent.Slug + " " + strconv.Itoa(f.TimesWorked)
		}
		out = append(out, words)
	}
	return strings.Join(out, ", ")
}
