package agents

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// What the agents of an import from a repository did, for the page of a factory: where each ticket is, and the figures of
// each step. The steps are those of keelgate.yml, or one for each agent when it names none.

const (
	// factoryFiguresWindow is what the figures of the steps cover, and factoryTicketsWindow how long ago a ticket's last run
	// may have started. A ticket with an open run is listed whatever its age.
	factoryFiguresWindow = 7 * 24 * time.Hour
	factoryTicketsWindow = 30 * 24 * time.Hour
	// maxFactoryRuns caps the runs the figures count, and maxFactoryTickets the tickets listed. The newest ones stay.
	maxFactoryRuns    = 2000
	maxFactoryTickets = 50
	// maxFactoryStops caps the way of one ticket.
	maxFactoryStops = 60
)

var errSpanFactoryActivity = errors.New("read the activity of a factory")

// FactoryActivity is what the runs of an import's agents say. It counts the runs the caller may read.
type FactoryActivity struct {
	// Since is the start of the window of Runs, CostUSD, Steps and Handovers.
	Since   time.Time `json:"since"`
	Runs    int       `json:"runs"`
	CostUSD float64   `json:"cost_usd"`
	// Capped reports more runs in the window than were counted.
	Capped bool `json:"capped"`
	// OthersHidden reports runs in the window that the caller may not read.
	OthersHidden bool              `json:"others_hidden"`
	Steps        []FactoryStep     `json:"steps"`
	Handovers    []FactoryHandover `json:"handovers"`
	// Tickets are those with a run since TicketsSince or an open one: first the ones that wait for a person's reply, then
	// those at work, then the rest, each group newest first.
	Tickets       []FactoryTicket `json:"tickets"`
	TicketsSince  time.Time       `json:"tickets_since"`
	TicketsCapped bool            `json:"tickets_capped"`
}

// FactoryStep is the figures of one step.
type FactoryStep struct {
	// Step is the id of the step, or the name of the agent when the import has no flow. It is "" for the runs whose step
	// is not known, as when a person started an agent that works at several.
	Step string `json:"step"`
	Runs int    `json:"runs"`
	// SentBack counts how often a ticket's next run stood at a step before this one. Nil when no step comes before.
	SentBack *int `json:"sent_back"`
	// MedianMs is the median time of the runs that ended, from start to end. Nil when none did.
	MedianMs *int64  `json:"median_ms"`
	CostUSD  float64 `json:"cost_usd"`
}

// FactoryHandover counts how often an agent's work started a run of another agent. Only an import without a flow has them.
type FactoryHandover struct {
	From string `json:"from"`
	To   string `json:"to"`
	Runs int    `json:"runs"`
}

// FactoryTicket is a ticket as the runs of the factory's agents show it. Runs and cost count those runs only.
type FactoryTicket struct {
	Ticket
	// Step is where Run stands, "" when that is not known.
	Step string `json:"step"`
	// Path is every run of the ticket with its step, oldest first.
	Path []FactoryStop `json:"path"`
}

// FactoryStop is a run on the way of a ticket.
type FactoryStop struct {
	Step string    `json:"step"`
	Run  TicketRun `json:"run"`
}

// factoryRun is a run of a factory's agents as stored.
type factoryRun struct {
	ID, Ticket, AgentID, TriggerID, DeliveryID string
	CreatedAt                                  time.Time
	StartedAt, CompletedAt                     *time.Time
	State                                      RunState
	// HandedOver is that of Run.
	HandedOver bool
	Readable   bool
}

// factoryRunReader is the storage of the figures. The Postgres repository implements it.
type factoryRunReader interface {
	// factoryRuns returns up to limit of the agents' runs created at since or later, newest first, and whether each is in scope.
	factoryRuns(ctx context.Context, tenantID string, scope RunScope, agentIDs []string, since time.Time, limit int) ([]factoryRun, error)
}

// SetFactoryRuns installs what the figures of a factory are read from.
func (s *RunService) SetFactoryRuns(r factoryRunReader) { s.factoryRuns = r }

// factoryPlan says at which step of a factory a run stands.
type factoryPlan struct {
	agents []string
	// steps are the ids of the steps in order.
	steps []string
	// byAgent and byTrigger are the steps of an agent and of a trigger, by their ids.
	byAgent, byTrigger map[string][]string
	// before are the steps that lead to a step.
	before map[string]map[string]bool
	// observed says that the import has no flow, so its handovers are read from the runs.
	observed bool
}

func newFactoryPlan(imp *RepositoryImport) factoryPlan {
	p := factoryPlan{byAgent: map[string][]string{}, byTrigger: map[string][]string{}, before: map[string]map[string]bool{}, observed: imp.Flow == nil}
	agents, triggers := appliedIDs(imp.Items, declarative.KindAgents), appliedIDs(imp.Items, declarative.KindTriggers)
	for _, item := range imp.Items {
		if item.Kind != declarative.KindAgents || item.ID == "" {
			continue
		}
		p.agents = append(p.agents, item.ID)
		if p.observed {
			p.steps = append(p.steps, item.Name)
			p.byAgent[item.ID] = []string{item.Name}
		}
	}
	if p.observed {
		return p
	}
	for _, s := range imp.Flow.Steps {
		p.steps = append(p.steps, s.ID)
		addStep(p.byAgent, agents, s.Agents, s.ID)
		addStep(p.byTrigger, triggers, s.Triggers, s.ID)
		p.mark(imp.Flow, s.ID, s.Next)
	}
	for _, start := range imp.Flow.Starts {
		for _, l := range start.Next {
			addStep(p.byTrigger, triggers, start.Triggers, l.Step)
		}
	}
	return p
}

// appliedIDs are the ids of the items of a kind that exist, by name.
func appliedIDs(items []ImportItem, kind string) map[string]string {
	out := map[string]string{}
	for _, item := range items {
		if item.Kind == kind && item.ID != "" {
			out[item.Name] = item.ID
		}
	}
	return out
}

// addStep adds step to the steps of each name that has an id.
func addStep(steps map[string][]string, ids map[string]string, names []string, step string) {
	for _, name := range names {
		if id := ids[name]; id != "" {
			steps[id] = append(steps[id], step)
		}
	}
}

// mark notes that from comes before every step that links lead to. A flow has no circle.
func (p factoryPlan) mark(f *repoimport.Flow, from string, links []repoimport.FlowLink) {
	for _, l := range links {
		if p.before[l.Step] == nil {
			p.before[l.Step] = map[string]bool{}
		}
		if p.before[l.Step][from] {
			continue
		}
		p.before[l.Step][from] = true
		if i := slices.IndexFunc(f.Steps, func(s repoimport.FlowStep) bool { return s.ID == l.Step }); i >= 0 {
			p.mark(f, from, f.Steps[i].Next)
		}
	}
}

// stepOf is the step that the run's trigger starts with this agent, else the only step the agent works at, else "".
func (p factoryPlan) stepOf(agentID, triggerID string) string {
	at := p.byAgent[agentID]
	for _, step := range p.byTrigger[triggerID] {
		if slices.Contains(at, step) {
			return step
		}
	}
	if len(at) == 1 {
		return at[0]
	}
	return ""
}

// FactoryActivity reads the activity of an import under the caller's run list scope.
func (s *RunService) FactoryActivity(ctx context.Context, imp *RepositoryImport, now time.Time) (FactoryActivity, error) {
	ctx, span := agentsTracer.Start(ctx, "agents.FactoryActivity")
	defer span.End()
	out, err := s.factoryActivity(ctx, imp, now)
	if err != nil {
		observability.RecordFailure(span, err, errSpanFactoryActivity)
	}
	return out, err
}

func (s *RunService) factoryActivity(ctx context.Context, imp *RepositoryImport, now time.Time) (FactoryActivity, error) {
	out := FactoryActivity{Since: now.Add(-factoryFiguresWindow).UTC(), TicketsSince: now.Add(-factoryTicketsWindow).UTC(),
		Steps: []FactoryStep{}, Handovers: []FactoryHandover{}, Tickets: []FactoryTicket{}}
	plan := newFactoryPlan(imp)
	if len(plan.agents) == 0 {
		return out, nil
	}
	scope, err := s.readableRunScope(ctx, imp.TenantID)
	if err != nil {
		return out, err
	}
	// One run past the cap says whether there are more.
	runs, err := s.factoryRuns.factoryRuns(ctx, imp.TenantID, scope, plan.agents, out.Since, maxFactoryRuns+1)
	if err != nil {
		return out, err
	}
	if out.Capped = len(runs) > maxFactoryRuns; out.Capped {
		runs = runs[:maxFactoryRuns]
	}
	slices.Reverse(runs)
	if err := s.addFactoryFigures(ctx, imp.TenantID, plan, runs, &out); err != nil {
		return out, err
	}
	return out, s.addFactoryTickets(ctx, imp.TenantID, scope, plan, &out)
}

// addFactoryFigures counts runs, which stand oldest first.
func (s *RunService) addFactoryFigures(ctx context.Context, tenantID string, plan factoryPlan, runs []factoryRun, out *FactoryActivity) error {
	var ids []string
	for _, r := range runs {
		if r.Readable {
			ids = append(ids, r.ID)
		}
	}
	out.Runs, out.OthersHidden = len(ids), len(ids) < len(runs)
	usage, err := s.repo.RunUsageTotals(ctx, tenantID, ids)
	if err != nil {
		return fmt.Errorf("read what a factory cost: %w", err)
	}
	steps := stepFigures(plan, runs, usage)
	handovers := map[[2]string]int{}
	for _, ticket := range byFactoryTicket(runs) {
		countSentBack(plan, ticket, steps)
		if plan.observed {
			countHandovers(plan, ticket, handovers)
		}
	}
	for _, id := range append(slices.Clone(plan.steps), "") {
		if step := steps[id]; step != nil {
			out.CostUSD += step.CostUSD
			out.Steps = append(out.Steps, *step)
		}
	}
	for pair, n := range handovers {
		out.Handovers = append(out.Handovers, FactoryHandover{From: pair[0], To: pair[1], Runs: n})
	}
	slices.SortFunc(out.Handovers, func(a, b FactoryHandover) int {
		return cmp.Or(cmp.Compare(b.Runs, a.Runs), cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	})
	return nil
}

// stepFigures sums the readable runs of each step. Every step of the plan has a line, and "" only when a run is there.
func stepFigures(plan factoryPlan, runs []factoryRun, usage map[string]RunUsage) map[string]*FactoryStep {
	steps, times := map[string]*FactoryStep{}, map[string][]int64{}
	for _, id := range plan.steps {
		steps[id] = &FactoryStep{Step: id}
		if len(plan.before[id]) > 0 {
			steps[id].SentBack = new(int)
		}
	}
	for _, r := range runs {
		if !r.Readable {
			continue
		}
		id := plan.stepOf(r.AgentID, r.TriggerID)
		if steps[id] == nil {
			steps[id] = &FactoryStep{Step: id}
		}
		steps[id].Runs++
		steps[id].CostUSD += usage[r.ID].CostUSD
		if r.StartedAt != nil && r.CompletedAt != nil {
			times[id] = append(times[id], max(0, r.CompletedAt.Sub(*r.StartedAt).Milliseconds()))
		}
	}
	for id, ms := range times {
		steps[id].MedianMs = new(medianOf(ms))
	}
	return steps
}

func medianOf(ms []int64) int64 {
	slices.Sort(ms)
	mid := len(ms) / 2
	if len(ms)%2 == 1 {
		return ms[mid]
	}
	return (ms[mid-1] + ms[mid]) / 2
}

// byFactoryTicket splits runs by their ticket and keeps their order.
func byFactoryTicket(runs []factoryRun) [][]factoryRun {
	var out [][]factoryRun
	at := map[string]int{}
	for _, r := range runs {
		i, ok := at[r.Ticket]
		if !ok {
			i = len(out)
			at[r.Ticket] = i
			out = append(out, nil)
		}
		out[i] = append(out[i], r)
	}
	return out
}

// countSentBack counts at each step how often the ticket's next run stood at a step before it. Runs of one step in a row
// count once, as when two agents check side by side. A hidden run or one at no known step hides the move.
func countSentBack(plan factoryPlan, runs []factoryRun, steps map[string]*FactoryStep) {
	last := ""
	for _, r := range runs {
		step := ""
		if r.Readable {
			step = plan.stepOf(r.AgentID, r.TriggerID)
		}
		if last != "" && step != "" && plan.before[last][step] {
			*steps[last].SentBack++
		}
		last = step
	}
}

// countHandovers counts from which agent to which the work went. The runs that one event started stand side by side: each
// takes over from each run of the event before. A hidden run between two others hides the move.
func countHandovers(plan factoryPlan, runs []factoryRun, out map[[2]string]int) {
	var last, group []factoryRun
	take := func() {
		if !slices.ContainsFunc(append(slices.Clone(last), group...), func(r factoryRun) bool { return !r.Readable }) {
			for _, to := range group {
				for _, from := range last {
					if a, b := plan.stepOf(from.AgentID, from.TriggerID), plan.stepOf(to.AgentID, to.TriggerID); to.HandedOver && a != b {
						out[[2]string{a, b}]++
					}
				}
			}
		}
		last, group = group, nil
	}
	for _, r := range runs {
		if len(group) > 0 && (r.DeliveryID == "" || r.DeliveryID != group[0].DeliveryID) {
			take()
		}
		group = append(group, r)
	}
	take()
}

func (s *RunService) addFactoryTickets(ctx context.Context, tenantID string, scope RunScope, plan factoryPlan, out *FactoryActivity) error {
	mine := scope
	mine.OnlyAgentTypeIDs = plan.agents
	places, err := s.tickets.ticketPage(ctx, tenantID, mine, ticketFilter{Since: out.TicketsSince, AnyChain: true}, nil, maxFactoryTickets+1)
	if err != nil {
		return err
	}
	if out.TicketsCapped = len(places) > maxFactoryTickets; out.TicketsCapped {
		places = places[:maxFactoryTickets]
	}
	if len(places) == 0 {
		return nil
	}
	ids := make([]string, len(places))
	for i, p := range places {
		ids[i] = p.ID
	}
	prefix, _, err := s.stages.StageLabelPrefix(ctx, tenantID)
	if err != nil {
		return err
	}
	all, err := s.tickets.ticketRuns(ctx, tenantID, scope, ids)
	if err != nil {
		return err
	}
	objects, err := s.tickets.ticketObjects(ctx, tenantID, ids)
	if err != nil {
		return err
	}
	runs, hidden, readable := ofFactory(plan, all)
	usage, err := s.repo.RunUsageTotals(ctx, tenantID, readable)
	if err != nil {
		return fmt.Errorf("read what the tickets of a factory cost: %w", err)
	}
	for _, id := range ids {
		t := FactoryTicket{Ticket: Ticket{ID: id, Runs: len(runs[id]), OthersHidden: hidden[id]}}
		// The ticket went into another one since the page was read, which lists its runs.
		if t.Runs == 0 {
			continue
		}
		t.Group, t.Run = whereIs(runs[id])
		for _, r := range runs[id] {
			t.CostUSD += usage[r.ID].CostUSD
			stop := FactoryStop{Step: plan.stepOf(r.Agent.ID, r.TriggerID), Run: r.TicketRun}
			if r.ID == t.Run.ID {
				t.Step = stop.Step
			}
			t.Path = append(t.Path, stop)
		}
		t.Path = t.Path[max(0, len(t.Path)-maxFactoryStops):]
		t.describe(objects, prefix)
		out.Tickets = append(out.Tickets, t)
	}
	return nil
}

// ofFactory splits the readable runs of the factory's agents by ticket, and says which tickets have hidden ones.
func ofFactory(plan factoryPlan, all []ticketRun) (runs map[string][]ticketRun, hidden map[string]bool, readable []string) {
	runs, hidden = map[string][]ticketRun{}, map[string]bool{}
	for _, r := range all {
		switch {
		case !slices.Contains(plan.agents, r.Agent.ID):
		case !r.Readable:
			hidden[r.Ticket] = true
		default:
			runs[r.Ticket] = append(runs[r.Ticket], r)
			readable = append(readable, r.ID)
		}
	}
	return runs, hidden, readable
}

// handleFactoryActivity handles GET /api/v1/repository-imports/{id}/activity.
func (c *Controller) handleFactoryActivity(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	imp, err := c.repositoryImports.Get(ctx, tenantFromContext(ctx), r.PathValue("id"))
	if err != nil {
		c.importRefused(ctx, w, err)
		return
	}
	out, err := c.runs.FactoryActivity(ctx, imp, time.Now())
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to read what the agents of the import did", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}
