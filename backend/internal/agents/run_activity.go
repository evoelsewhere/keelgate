package agents

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/usagewindow"
)

// How runs ended over a period: by bucket, by agent, and why those that failed did.

const (
	// activityAgents is how many agents an activity names, those with the most unsuccessful runs first.
	activityAgents = 100
	// failuresRead is how many failed runs are read for their reasons, the newest first.
	failuresRead = 2000
	// failureAgents is how many agents a reason names, those it hit most first.
	failureAgents = 5
)

// unsuccessfulStates are the states of a run that ended without completing.
var unsuccessfulStates = []string{string(RunStateFailed), string(RunStateBudgetExhausted)}

// RunEnds counts the runs that ended, by how.
type RunEnds struct {
	Completed       int64 `json:"completed"`
	Failed          int64 `json:"failed"`
	BudgetExhausted int64 `json:"budget_exhausted"`
}

// add counts n runs that ended in state.
func (e *RunEnds) add(state RunState, n int64) {
	switch state {
	case RunStateCompleted:
		e.Completed += n
	case RunStateFailed:
		e.Failed += n
	case RunStateBudgetExhausted:
		e.BudgetExhausted += n
	}
}

func (e RunEnds) unsuccessful() int64 { return e.Failed + e.BudgetExhausted }
func (e RunEnds) total() int64        { return e.Completed + e.unsuccessful() }

// RunBucket is the runs that ended in [Start, End).
type RunBucket struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	RunEnds
}

// AgentActivity is how the runs of one agent ended.
type AgentActivity struct {
	Agent RunAgentRef `json:"agent"`
	RunEnds
	// P95Ms is the duration that 95% of the agent's completed and failed runs stayed within, 0 without any.
	P95Ms int64 `json:"p95_ms"`
	// Trend is how many of its runs ended in each bucket.
	Trend []int64 `json:"trend"`
}

// PreviousActivity is the same stretch one period earlier.
type PreviousActivity struct {
	RunEnds
	// MedianMs is the median duration of the completed and failed runs, 0 without any.
	MedianMs int64 `json:"median_ms"`
}

// RunActivity is how the runs a caller may read ended over a period.
type RunActivity struct {
	TimeZone string `json:"time_zone"`
	RunEnds
	Buckets  []RunBucket      `json:"buckets"`
	Previous PreviousActivity `json:"previous"`
	// Agents are at most activityAgents of AgentsTotal, those with the most unsuccessful runs first.
	Agents      []AgentActivity `json:"agents"`
	AgentsTotal int             `json:"agents_total"`
}

// newRunActivity is an activity without runs, with every bucket of w.
func newRunActivity(w usagewindow.Window) RunActivity {
	out := RunActivity{TimeZone: w.End.Location().String(), Buckets: make([]RunBucket, len(w.Buckets)), Agents: []AgentActivity{}}
	for i, start := range w.Buckets {
		out.Buckets[i] = RunBucket{Start: start, End: w.BucketEnd(i)}
	}
	return out
}

// endedRuns is how many runs of one agent ended in one state in bucket, from 0.
type endedRuns struct {
	agentTypeID string
	bucket      int
	state       RunState
	count       int64
}

// agentDuration names an agent and its P95Ms.
type agentDuration struct {
	RunAgentRef
	p95Ms int64
}

// fill sums rows into the buckets and the agents. An agent without a row is left out.
func (a *RunActivity) fill(rows []endedRuns, agents []agentDuration) {
	byID := make(map[string]*AgentActivity, len(agents))
	for _, d := range agents {
		byID[d.ID] = &AgentActivity{Agent: d.RunAgentRef, P95Ms: d.p95Ms, Trend: make([]int64, len(a.Buckets))}
	}
	for _, r := range rows {
		if r.bucket < 0 || r.bucket >= len(a.Buckets) {
			continue
		}
		a.add(r.state, r.count)
		a.Buckets[r.bucket].add(r.state, r.count)
		if agent := byID[r.agentTypeID]; agent != nil {
			agent.add(r.state, r.count)
			agent.Trend[r.bucket] += r.count
		}
	}
	for _, agent := range byID {
		if agent.total() > 0 {
			a.Agents = append(a.Agents, *agent)
		}
	}
	slices.SortFunc(a.Agents, func(x, y AgentActivity) int {
		return cmp.Or(cmp.Compare(y.unsuccessful(), x.unsuccessful()), cmp.Compare(y.total(), x.total()),
			cmp.Compare(x.Agent.Name, y.Agent.Name), cmp.Compare(x.Agent.ID, y.Agent.ID))
	})
	a.AgentsTotal = len(a.Agents)
	a.Agents = a.Agents[:min(len(a.Agents), activityAgents)]
}

// AgentCount is how many runs of one agent.
type AgentCount struct {
	Agent RunAgentRef `json:"agent"`
	Count int64       `json:"count"`
}

// FailureReason is one reason runs ended without completing.
type FailureReason struct {
	// Error is one of the codes of events.Enum("run_error"). It is events.RunErrorUnknown for a run that recorded none.
	Error  string    `json:"error"`
	Count  int64     `json:"count"`
	LastAt time.Time `json:"last_at"`
	// Agents are at most failureAgents of AgentsTotal, those with the most such runs first.
	Agents      []AgentCount `json:"agents"`
	AgentsTotal int          `json:"agents_total"`
}

// RunFailures is why runs failed, or stopped at a budget, over a period.
type RunFailures struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Total counts the runs that were read. Capped says that these are the newest, and that there may be more.
	Total   int64           `json:"total"`
	Capped  bool            `json:"capped"`
	Reasons []FailureReason `json:"reasons"`
}

// failedRuns is how many runs of one agent ended for one reason, and when the last did.
type failedRuns struct {
	error  string
	agent  RunAgentRef
	count  int64
	lastAt time.Time
}

// newRunFailures groups rows by reason, the most frequent first.
func newRunFailures(from, to time.Time, rows []failedRuns) RunFailures {
	out := RunFailures{From: from, To: to, Reasons: []FailureReason{}}
	byError := map[string]*FailureReason{}
	for _, r := range rows {
		reason := byError[r.error]
		if reason == nil {
			reason = &FailureReason{Error: r.error}
			byError[r.error] = reason
		}
		out.Total += r.count
		reason.Count += r.count
		reason.Agents = append(reason.Agents, AgentCount{Agent: r.agent, Count: r.count})
		if r.lastAt.After(reason.LastAt) {
			reason.LastAt = r.lastAt
		}
	}
	for _, reason := range byError {
		slices.SortFunc(reason.Agents, func(a, b AgentCount) int {
			return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Agent.Name, b.Agent.Name), cmp.Compare(a.Agent.ID, b.Agent.ID))
		})
		reason.AgentsTotal = len(reason.Agents)
		reason.Agents = reason.Agents[:min(len(reason.Agents), failureAgents)]
		out.Reasons = append(out.Reasons, *reason)
	}
	slices.SortFunc(out.Reasons, func(a, b FailureReason) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Error, b.Error))
	})
	out.Capped = out.Total >= failuresRead
	return out
}

// runErrorSQL is why the run of the alias ended without completing: one of the codes in the text[] parameter known. It is
// read as lastRunError reads it, and holds for a run in one of unsuccessfulStates.
func runErrorSQL(alias string, known int) string {
	return fmt.Sprintf(`CASE WHEN %[1]s.state = '%[3]s' THEN '%[4]s' ELSE COALESCE((
			SELECT CASE WHEN e.payload->>'code' = ANY($%[2]d::text[]) THEN e.payload->>'code' END
			FROM   run_events e
			WHERE  e.run_id = %[1]s.id AND e.event_type = 'run_error'
			ORDER  BY e.sequence_no DESC LIMIT 1), '%[5]s') END`,
		alias, known, RunStateBudgetExhausted, events.RunErrorBudgetExhausted, events.RunErrorUnknown)
}

// RunActivity returns how the runs the caller may read ended, for the period's window ending at now.
func (s *RunService) RunActivity(ctx context.Context, period usagewindow.Period, now time.Time) (RunActivity, error) {
	tenantID := tenantFromContext(ctx)
	ctx, span := agentsTracer.Start(ctx, "agents.RunActivity")
	defer span.End()
	scope, err := s.readableRunScope(ctx, tenantID)
	if err != nil {
		observability.RecordFailure(span, err, errSpanRunScope)
		return RunActivity{}, err
	}
	out, err := s.repo.RunActivity(ctx, tenantID, scope, usagewindow.For(period, now))
	if err != nil {
		observability.RecordFailure(span, err, errSpanRunActivity)
		return RunActivity{}, fmt.Errorf("run activity: %w", err)
	}
	return out, nil
}

// RunFailures returns why the runs the caller may read failed, for the period's window ending at now.
func (s *RunService) RunFailures(ctx context.Context, period usagewindow.Period, now time.Time) (RunFailures, error) {
	tenantID := tenantFromContext(ctx)
	ctx, span := agentsTracer.Start(ctx, "agents.RunFailures")
	defer span.End()
	scope, err := s.readableRunScope(ctx, tenantID)
	if err != nil {
		observability.RecordFailure(span, err, errSpanRunScope)
		return RunFailures{}, err
	}
	w := usagewindow.For(period, now)
	out, err := s.repo.RunFailures(ctx, tenantID, scope, w.Start, w.End)
	if err != nil {
		observability.RecordFailure(span, err, errSpanRunFailures)
		return RunFailures{}, fmt.Errorf("run failures: %w", err)
	}
	return out, nil
}

// handleRunActivity handles GET /api/v1/runs/activity?period=24h|7d|30d|90d&time_zone=: how the runs the caller may read
// ended, by bucket and by agent, and the same stretch one period earlier.
func (c *Controller) handleRunActivity(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	period, now, ok := c.parsePeriod(w, r)
	if !ok {
		return
	}
	out, err := c.runs.RunActivity(ctx, period, now)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to read the run activity", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}

// handleRunFailures handles GET /api/v1/runs/failures?period=24h|7d|30d|90d&time_zone=: why the runs the caller may read
// failed. It reads at most failuresRead runs.
func (c *Controller) handleRunFailures(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	period, now, ok := c.parsePeriod(w, r)
	if !ok {
		return
	}
	out, err := c.runs.RunFailures(ctx, period, now)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to read why runs failed", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}
