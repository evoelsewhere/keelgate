package agents

import (
	"slices"
	"time"
)

// Where the time of a ticket went. It is computed when it is read, from its runs and the run_state events they left.

const (
	// maxTicketTimeRuns caps the runs one read counts. The newest ones stay.
	maxTicketTimeRuns = 200
	// maxRunStateChanges caps the changes read of one run. The time after the last one read is not known.
	maxRunStateChanges = 500
	// frequentAgentTimes is from how many times on an agent's work on one ticket stands out.
	frequentAgentTimes = 3
	// longBetweenRuns is how long a ticket must have been without a run before that can stand out.
	longBetweenRuns = time.Hour
)

// runPhase is what a run does at a moment. Of several runs of a ticket at once the highest phase is the ticket's.
type runPhase int

const (
	phaseNone runPhase = iota
	// phaseOpenIdle is a run that is open without work. Whether a person is expected to reply is not known.
	phaseOpenIdle
	// phaseUnknown is a run past its start with no event that says what it did.
	phaseUnknown
	phaseQueued
	phaseStarting
	phaseWorking
	runPhases
)

// phaseOf is the phase of a run in state s. An ended run and an unknown state have none.
func phaseOf(s RunState) (p runPhase, ok bool) {
	switch s {
	case RunStatePending:
		return phaseQueued, true
	case RunStateStarting:
		return phaseStarting, true
	case RunStateActive:
		return phaseWorking, true
	case RunStateIdle, RunStateCompleting:
		return phaseOpenIdle, true
	case RunStateCompleted, RunStateFailed, RunStateBudgetExhausted, RunStateTerminated:
	}
	return phaseNone, false
}

// stateChange is a run_state event.
type stateChange struct {
	State RunState
	At    time.Time
}

// timedRun is a run as its time is computed from. Changes are in the order they were recorded.
type timedRun struct {
	ID        string
	Agent     RunAgentRef
	State     RunState
	RerunOf   string
	CreatedAt time.Time
	// StartedAt is when the run got its place on an instance, nil while it is queued.
	StartedAt   *time.Time
	CompletedAt *time.Time
	UpdatedAt   time.Time
	Changes     []stateChange
}

// runSpan is a part of a run in one phase.
type runSpan struct {
	Phase    runPhase
	From, To time.Time
}

// end is when the run ended, or now while it is open. It is never before the run's creation.
func (r timedRun) end(now time.Time) time.Time {
	end := now
	if r.State.Terminal() {
		end = r.UpdatedAt
		switch {
		case r.CompletedAt != nil:
			end = *r.CompletedAt
		case len(r.Changes) > 0:
			end = r.Changes[len(r.Changes)-1].At
		}
	}
	return latest(r.CreatedAt, end)
}

// began reports whether the run's state says that its agent was given work. A failed or terminated run may have ended before.
func (r timedRun) began() bool {
	switch r.State {
	case RunStateActive, RunStateIdle, RunStateCompleting, RunStateCompleted, RunStateBudgetExhausted:
		return true
	case RunStatePending, RunStateStarting, RunStateFailed, RunStateTerminated:
	}
	return false
}

// spans splits the run's life into phases that follow each other without a hole. A time out of order moves to the nearest
// one that keeps the order, so no span is negative.
func (r timedRun) spans(now time.Time) []runSpan {
	var out []runSpan
	phase, since, end := phaseQueued, r.CreatedAt, r.end(now)
	enter := func(next runPhase, at time.Time) {
		if at = latest(since, at); at.After(end) {
			at = end
		}
		if at.After(since) {
			out = append(out, runSpan{Phase: phase, From: since, To: at})
		}
		phase, since = next, at
	}
	if r.StartedAt != nil {
		enter(phaseStarting, *r.StartedAt)
	}
	for _, c := range r.Changes {
		if next, ok := phaseOf(c.State); ok {
			enter(next, c.At)
		}
	}
	n := len(r.Changes)
	cut := n >= maxRunStateChanges && !r.Changes[n-1].State.Terminal()
	if cut || r.began() && (phase == phaseQueued || phase == phaseStarting) {
		phase = phaseUnknown
	}
	// The event of the last change may be missing, or not be written yet.
	if stored, ok := phaseOf(r.State); ok && stored != phase {
		enter(stored, r.UpdatedAt)
	}
	enter(phaseNone, end)
	return out
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// TimeParts is time by what happened in it, in milliseconds.
type TimeParts struct {
	// QueuedMs is the time until a run got its place on an instance, also over starts that failed.
	QueuedMs   int64 `json:"queued_ms"`
	StartingMs int64 `json:"starting_ms"`
	WorkingMs  int64 `json:"working_ms"`
	// OpenIdleMs is the time a run was open without work.
	OpenIdleMs int64 `json:"open_idle_ms"`
	// UnknownMs is the time after the start of a run that left no event to say what it did.
	UnknownMs int64 `json:"unknown_ms"`
}

// phaseTimes is the time in each phase.
type phaseTimes [runPhases]time.Duration

func (t phaseTimes) parts() TimeParts {
	return TimeParts{
		QueuedMs: t[phaseQueued].Milliseconds(), StartingMs: t[phaseStarting].Milliseconds(), WorkingMs: t[phaseWorking].Milliseconds(),
		OpenIdleMs: t[phaseOpenIdle].Milliseconds(), UnknownMs: t[phaseUnknown].Milliseconds(),
	}
}

func (t *phaseTimes) add(spans []runSpan) {
	for _, s := range spans {
		t[s.Phase] += s.To.Sub(s.From)
	}
}

// foldSpans is the time of a ticket by the highest phase any of its runs was in. Runs side by side count once, and
// phaseNone is the time in which there was no run.
func foldSpans(spans []runSpan) phaseTimes {
	type edge struct {
		at    time.Time
		phase runPhase
		by    int
	}
	edges := make([]edge, 0, 2*len(spans))
	for _, s := range spans {
		edges = append(edges, edge{s.From, s.Phase, 1}, edge{s.To, s.Phase, -1})
	}
	slices.SortFunc(edges, func(a, b edge) int { return a.at.Compare(b.at) })
	var out phaseTimes
	var open [runPhases]int
	for i, e := range edges {
		if i > 0 {
			top := phaseWorking
			for top > phaseNone && open[top] == 0 {
				top--
			}
			out[top] += e.at.Sub(edges[i-1].at)
		}
		open[e.phase] += e.by
	}
	return out
}

// TicketTime is where the time of a ticket went, over the runs the caller may read.
type TicketTime struct {
	TicketID string `json:"ticket_id"`
	// From is the creation of the first run counted, and To the end of the last one, or now while Open.
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Open reports a run that has not ended.
	Open bool `json:"open"`
	Runs int  `json:"runs"`
	// OthersHidden reports runs of the ticket that the caller may not read. They are in no figure.
	OthersHidden bool `json:"others_hidden"`
	// Capped reports that the ticket has older runs that are not counted.
	Capped bool  `json:"capped"`
	WallMs int64 `json:"wall_ms"`
	// TimeParts and BetweenRunsMs add up to WallMs. Where runs overlap, a moment counts once: as work, else as a start, else as
	// the queue, else as not known, else as open without work.
	TimeParts
	// BetweenRunsMs is the time in which the ticket had no run.
	BetweenRunsMs int64 `json:"between_runs_ms"`
	// Agents are in the order they came to the ticket.
	Agents []TicketAgentTime `json:"agents"`
	Flags  []TicketFlag      `json:"flags"`
}

// TicketAgentTime is an agent's part in a ticket.
type TicketAgentTime struct {
	Agent RunAgentRef `json:"agent"`
	Runs  int         `json:"runs"`
	// TimesWorked is how often the agent was given work. A run and those that run it again after it failed are one time.
	TimesWorked int `json:"times_worked"`
	// TimeParts sums the agent's runs, each for itself.
	TimeParts
}

// TicketFlagRule names what stands out in a ticket's time.
type TicketFlagRule string

// The rules.
const (
	// TicketFlagAgentCameBack is an agent that worked on the ticket frequentAgentTimes or more.
	TicketFlagAgentCameBack TicketFlagRule = "agent_came_back"
	// TicketFlagMostlyBetweenRuns is a ticket without a run for more than half of its time and more than longBetweenRuns.
	TicketFlagMostlyBetweenRuns TicketFlagRule = "mostly_between_runs"
)

// TicketFlag is a rule that applies to a ticket.
type TicketFlag struct {
	Rule TicketFlagRule `json:"rule"`
	// Agent and TimesWorked are set for TicketFlagAgentCameBack.
	Agent       *RunAgentRef `json:"agent,omitempty"`
	TimesWorked int          `json:"times_worked,omitempty"`
}

// timeOfTicket is where the time of runs went, seen at now. runs stand oldest first and are not empty.
func timeOfTicket(runs []timedRun, now time.Time) TicketTime {
	out := TicketTime{From: runs[0].CreatedAt, To: runs[0].CreatedAt, Runs: len(runs), Agents: []TicketAgentTime{}, Flags: []TicketFlag{}}
	var all []runSpan
	var times []phaseTimes
	place := map[string]int{}    // of an agent in Agents
	first := map[string]string{} // the run that a run runs again, over several tries
	counted := map[string]bool{} // first runs whose work is in TimesWorked
	for _, r := range runs {
		spans := r.spans(now)
		all = append(all, spans...)
		out.To, out.Open = latest(out.To, r.end(now)), out.Open || !r.State.Terminal()

		i, known := place[r.Agent.ID]
		if !known {
			i = len(out.Agents)
			place[r.Agent.ID] = i
			out.Agents, times = append(out.Agents, TicketAgentTime{Agent: r.Agent}), append(times, phaseTimes{})
		}
		out.Agents[i].Runs++
		times[i].add(spans)

		first[r.ID] = r.ID
		if of, ok := first[r.RerunOf]; ok {
			first[r.ID] = of
		}
		worked := slices.ContainsFunc(spans, func(s runSpan) bool { return s.Phase == phaseWorking || s.Phase == phaseUnknown })
		if worked && !counted[first[r.ID]] {
			counted[first[r.ID]] = true
			out.Agents[i].TimesWorked++
		}
	}
	for i := range out.Agents {
		a := &out.Agents[i]
		a.TimeParts = times[i].parts()
		if a.TimesWorked >= frequentAgentTimes {
			out.Flags = append(out.Flags, TicketFlag{Rule: TicketFlagAgentCameBack, Agent: &a.Agent, TimesWorked: a.TimesWorked})
		}
	}
	total, wall := foldSpans(all), out.To.Sub(out.From)
	out.TimeParts, out.BetweenRunsMs, out.WallMs = total.parts(), total[phaseNone].Milliseconds(), wall.Milliseconds()
	if total[phaseNone] > longBetweenRuns && total[phaseNone] > wall/2 {
		out.Flags = append(out.Flags, TicketFlag{Rule: TicketFlagMostlyBetweenRuns})
	}
	return out
}
