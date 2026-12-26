package agents

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// The page of tickets. A ticket is a link chain that holds an issue or a pull request, or a run in no chain that does.

// TicketGroup is whom a ticket waits for, in the order of the page.
type TicketGroup string

// The groups. The SQL of the page counts them from 0.
const (
	// TicketWaiting is a ticket with a run that waits for a person's reply.
	TicketWaiting TicketGroup = "waiting"
	// TicketWorking is a ticket with a run at work or in the queue.
	TicketWorking TicketGroup = "working"
	// TicketResting is any other ticket, also one whose last run failed.
	TicketResting TicketGroup = "resting"
)

// Ticket is one line of the page. State, cost and runs are those of the runs the caller may read.
type Ticket struct {
	ID    string      `json:"id"`
	Group TicketGroup `json:"group"`
	// Title is empty when no delivery told it.
	Title string `json:"title"`
	// Objects are the ticket's issues and pull requests. The first one names it.
	Objects []TicketObject `json:"objects"`
	// Stage is the stage set last on any of Objects. StageUnknown says that there is none to show and that the labels of
	// at least one object are not known.
	Stage        *TicketStage `json:"stage"`
	StageUnknown bool         `json:"stage_unknown"`
	// Run is the run that waits for a person, else the newest one at work, else the newest one.
	Run     TicketRun `json:"run"`
	Runs    int       `json:"runs"`
	CostUSD float64   `json:"cost_usd"`
	// OthersHidden reports runs of the ticket that the caller may not read.
	OthersHidden bool `json:"others_hidden"`
}

// TicketObject is an issue or a pull request of a ticket.
type TicketObject struct {
	Key      string        `json:"key"`
	Kind     RunSourceKind `json:"kind"`
	Provider string        `json:"provider"`
	// Label is the reference people read, such as acme/api#12.
	Label        string       `json:"label"`
	Title        string       `json:"title"`
	URL          string       `json:"url"`
	Stage        *TicketStage `json:"stage"`
	StageUnknown bool         `json:"stage_unknown"`
	// HeardAt is when the provider last sent something about it, nil when nothing is known.
	HeardAt *time.Time `json:"heard_at"`
}

// TicketStage is the part of a stage label after the tenant's prefix.
type TicketStage struct {
	Name string `json:"name"`
	// Since is when the label was set, nil when that was not seen.
	Since *time.Time `json:"since"`
}

// TicketRun is the run that says where a ticket is.
type TicketRun struct {
	ID    string      `json:"id"`
	Agent RunAgentRef `json:"agent"`
	State RunState    `json:"state"`
	// Since is when the run was queued or started, began to wait, or ended.
	Since time.Time `json:"since"`
}

// TicketPage is a page of tickets.
type TicketPage struct {
	Tickets []Ticket `json:"tickets"`
	// StagePrefix is the tenant's prefix of a stage label. Empty shows no stage.
	StagePrefix         string  `json:"stage_prefix"`
	StagePrefixDeclared bool    `json:"stage_prefix_declared"`
	NextCursor          *string `json:"next_cursor"`
	Limit               int     `json:"limit"`
}

// ticketPlace is where a ticket stands on the page, and the cursor of the page after it.
type ticketPlace struct {
	Group int       `json:"g"`
	At    time.Time `json:"a"`
	ID    string    `json:"i"`
}

func (p ticketPlace) encode() (string, error) {
	b, err := json.Marshal(p)
	return base64.RawURLEncoding.EncodeToString(b), err
}

// decodeTicketCursor reads what encode wrote, nil for the first page.
func decodeTicketCursor(raw string) (*ticketPlace, error) {
	if raw == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidRunCursor, err)
	}
	var p ticketPlace
	if err := json.Unmarshal(b, &p); err != nil || p.ID == "" || strings.ContainsRune(p.ID, 0) || p.Group < 0 || p.Group > 2 {
		return nil, ErrInvalidRunCursor
	}
	return &p, nil
}

// ticketRun is a run of a ticket as stored.
type ticketRun struct {
	TicketRun
	Ticket, DeliveryID, TriggerID string
	CreatedAt                     time.Time
	Readable                      bool
}

// ticketLabel is a label as keelgate-triggers stores it in trigger_tickets.
type ticketLabel struct {
	Name  string     `json:"name"`
	Since *time.Time `json:"since"`
}

// ticketObject is an object of a ticket as stored. Labels are nil when they are not known.
type ticketObject struct {
	TicketObject
	Ticket string
	Labels []ticketLabel
}

// ticketFilter says which tickets a page holds. The zero value takes every run, and only tickets with an issue or a pull request.
type ticketFilter struct {
	// Since leaves out the runs created before it, unless they are open.
	Since time.Time
	// AnyChain takes every link chain, also one that holds neither an issue nor a pull request.
	AnyChain bool
}

// ticketReader is the storage of the page. The Postgres repository implements it.
type ticketReader interface {
	// ticketPage returns up to limit of the tickets with a run in scope after the place, in the order of the page.
	ticketPage(ctx context.Context, tenantID string, scope RunScope, filter ticketFilter, after *ticketPlace, limit int) ([]ticketPlace, error)
	// ticketRuns returns the runs of the tickets, oldest first, and whether each is in scope.
	ticketRuns(ctx context.Context, tenantID string, scope RunScope, tickets []string) ([]ticketRun, error)
	// ticketObjects returns the issues and pull requests of the tickets, in the order their runs named them.
	ticketObjects(ctx context.Context, tenantID string, tickets []string) ([]ticketObject, error)
}

// stagePrefixes tells a tenant's prefix of stage labels. AgentDefaultsService implements it.
type stagePrefixes interface {
	StageLabelPrefix(ctx context.Context, tenantID string) (prefix string, declared bool, err error)
}

// SetTickets installs what the page of tickets reads.
func (s *RunService) SetTickets(r ticketReader, p stagePrefixes) { s.tickets, s.stages = r, p }

// Tickets returns a page of the tickets with a run the caller may read, under the run list's scope.
func (s *RunService) Tickets(ctx context.Context, after *ticketPlace, limit int) (TicketPage, error) {
	tenantID := tenantFromContext(ctx)
	ctx, span := agentsTracer.Start(ctx, "agents.Tickets")
	defer span.End()
	scope, err := s.readableRunScope(ctx, tenantID)
	if err != nil {
		observability.RecordFailure(span, err, errSpanRunScope)
		return TicketPage{}, err
	}
	page, err := s.readTickets(ctx, tenantID, scope, after, limit)
	if err != nil {
		observability.RecordFailure(span, err, errSpanListTickets)
		return TicketPage{}, err
	}
	return page, nil
}

func (s *RunService) readTickets(ctx context.Context, tenantID string, scope RunScope, after *ticketPlace, limit int) (TicketPage, error) {
	out := TicketPage{Tickets: []Ticket{}, Limit: limit}
	var err error
	if out.StagePrefix, out.StagePrefixDeclared, err = s.stages.StageLabelPrefix(ctx, tenantID); err != nil {
		return TicketPage{}, err
	}
	// One place past the page says whether another page follows.
	places, err := s.tickets.ticketPage(ctx, tenantID, scope, ticketFilter{}, after, limit+1)
	if err != nil {
		return TicketPage{}, err
	}
	if len(places) > limit {
		places = places[:limit]
		next, encodeErr := places[limit-1].encode()
		if encodeErr != nil {
			return TicketPage{}, fmt.Errorf("encode the cursor of tickets: %w", encodeErr)
		}
		out.NextCursor = &next
	}
	if len(places) == 0 {
		return out, nil
	}
	ids := make([]string, len(places))
	for i, p := range places {
		ids[i] = p.ID
	}
	runs, err := s.tickets.ticketRuns(ctx, tenantID, scope, ids)
	if err != nil {
		return TicketPage{}, err
	}
	objects, err := s.tickets.ticketObjects(ctx, tenantID, ids)
	if err != nil {
		return TicketPage{}, err
	}
	var readable []string
	byTicket := make(map[string][]ticketRun, len(ids))
	for _, r := range runs {
		byTicket[r.Ticket] = append(byTicket[r.Ticket], r)
		if r.Readable {
			readable = append(readable, r.ID)
		}
	}
	usage, err := s.repo.RunUsageTotals(ctx, tenantID, readable)
	if err != nil {
		return TicketPage{}, fmt.Errorf("read what the tickets cost: %w", err)
	}
	for _, id := range ids {
		t := Ticket{ID: id}
		mine := slices.DeleteFunc(slices.Clone(byTicket[id]), func(r ticketRun) bool { return !r.Readable })
		// The ticket went into another one since the page was read, which lists its runs.
		if len(mine) == 0 {
			continue
		}
		t.Runs, t.OthersHidden = len(mine), len(byTicket[id]) > len(mine)
		for _, r := range mine {
			t.CostUSD += usage[r.ID].CostUSD
		}
		t.Group, t.Run = whereIs(mine)
		t.describe(objects, out.StagePrefix)
		out.Tickets = append(out.Tickets, t)
	}
	return out, nil
}

// whereIs is the group of a ticket and the run that says so. runs are not empty and stand oldest first. A run waits for a
// person while no later event started another run: whoever started that one has gone on with the ticket. The page's SQL
// holds the same rule.
func whereIs(runs []ticketRun) (TicketGroup, TicketRun) {
	last := runs[len(runs)-1]
	for i, r := range slices.Backward(runs) {
		if i < len(runs)-1 && (r.DeliveryID == "" || r.DeliveryID != last.DeliveryID) {
			break
		}
		if r.State == RunStateIdle {
			return TicketWaiting, r.TicketRun
		}
	}
	for _, r := range slices.Backward(runs) {
		if slices.Contains(liveRunStates, r.State) {
			return TicketWorking, r.TicketRun
		}
	}
	return TicketResting, last.TicketRun
}

// describe sets the ticket's objects, its title and its stage. The first issue with a title names the ticket, else the first
// pull request with one, since a pull request comes from an issue.
func (t *Ticket) describe(objects []ticketObject, prefix string) {
	t.Objects = []TicketObject{}
	for _, o := range objects {
		if o.Ticket != t.ID {
			continue
		}
		if prefix != "" {
			o.Stage, o.StageUnknown = stageOf(o.Labels, prefix), o.Labels == nil
		}
		t.Objects = append(t.Objects, o.TicketObject)
	}
	slices.SortStableFunc(t.Objects, func(a, b TicketObject) int { return cmp.Compare(namingRank(a), namingRank(b)) })
	if len(t.Objects) > 0 {
		t.Title = t.Objects[0].Title
	}
	for _, o := range t.Objects {
		if laterStage(o.Stage, t.Stage) {
			t.Stage = o.Stage
		}
	}
	t.StageUnknown = t.Stage == nil && slices.ContainsFunc(t.Objects, func(o TicketObject) bool { return o.StageUnknown })
}

func namingRank(o TicketObject) int {
	rank := 0
	if o.Title == "" {
		rank += 2
	}
	if o.Kind != RunSourceIssue {
		rank++
	}
	return rank
}

// stageOf is the stage among labels, nil for none. Of several the one set last counts.
func stageOf(labels []ticketLabel, prefix string) *TicketStage {
	var out *TicketStage
	for _, l := range labels {
		name, ok := strings.CutPrefix(l.Name, prefix)
		if name = strings.TrimSpace(name); !ok || name == "" {
			continue
		}
		if s := (&TicketStage{Name: name, Since: l.Since}); laterStage(s, out) {
			out = s
		}
	}
	return out
}

// laterStage reports whether a was set after b. A stage whose time is not known is older than one whose time is.
func laterStage(a, b *TicketStage) bool {
	switch {
	case a == nil:
		return false
	case b == nil:
		return true
	case a.Since == nil || b.Since == nil:
		return a.Since != nil
	}
	return a.Since.After(*b.Since)
}

// handleTickets handles GET /api/v1/runs/tickets?limit=&cursor=, clamping limit to maxRunsLimit.
func (c *Controller) handleTickets(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	limit := defaultRunsLimit
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeInvalidField, "limit must be a positive integer", map[string]any{"field": "limit"}), err)
			return
		}
		limit = min(n, maxRunsLimit)
	}
	after, err := decodeTicketCursor(q.Get("cursor"))
	if errors.Is(err, ErrInvalidRunCursor) {
		api.ErrorResponse(ctx, w, c.logger, api.ValidationError(api.ErrCodeInvalidField, "cursor is not a valid pagination cursor", map[string]any{"field": "cursor"}), err)
		return
	}
	page, err := c.runs.Tickets(ctx, after, limit)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to list the tickets", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, page)
}
