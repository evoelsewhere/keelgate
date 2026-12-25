package agents

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// ticketHarness starts and ends the runs of one tenant.
type ticketHarness struct {
	t      *testing.T
	r      *PostgresRepository
	tenant string
	agent  string
}

func newTicketHarness(t *testing.T) ticketHarness {
	t.Helper()
	r, tenant := testRunRepo(t)
	t.Cleanup(func() {
		_, _ = r.pool.Exec(context.Background(), `DELETE FROM policy_ticket_limits WHERE tenant_id = $1`, tenant)
	})
	return ticketHarness{t: t, r: r, tenant: tenant, agent: seedRunAgentType(t, r, tenant, IdentityModeAutonomous).ID}
}

func (h ticketHarness) limit(usd float64) {
	h.t.Helper()
	if _, err := h.r.pool.Exec(context.Background(), `
		INSERT INTO policy_ticket_limits (tenant_id, limit_usd) VALUES ($1, $2)
		ON CONFLICT (tenant_id) DO UPDATE SET limit_usd = EXCLUDED.limit_usd`, h.tenant, usd); err != nil {
		h.t.Fatal(err)
	}
}

// start creates a run about sources, by a trigger or by a person.
func (h ticketHarness) start(byTrigger bool, sources ...RunSource) (string, error) {
	run := Run{ID: uuid.NewString(), TenantID: h.tenant, AgentTypeID: h.agent, CreatedBy: "bob", Sources: sources}
	if byTrigger {
		run.StartedBy = &StartedByTrigger{TriggerID: "t", TriggerKind: "webhook", DeliveryID: uuid.NewString()}
	}
	_, linkErr, err := h.r.CreateRun(context.Background(), run)
	return run.ID, errors.Join(linkErr, err)
}

func (h ticketHarness) mustStart(byTrigger bool, sources ...RunSource) string {
	h.t.Helper()
	id, err := h.start(byTrigger, sources...)
	if err != nil {
		h.t.Fatalf("start: %v", err)
	}
	return id
}

func (h ticketHarness) mustRefuse(name string, sources ...RunSource) {
	h.t.Helper()
	id, err := h.start(true, sources...)
	if limit, ok := errors.AsType[*TicketLimitError](err); !ok || limit.LimitUSD == 0 {
		h.t.Fatalf("%s: start = %v, want a TicketLimitError", name, err)
	}
	if _, err := h.r.GetRun(context.Background(), id); !errors.Is(err, ErrNotFound) {
		h.t.Errorf("%s: the refused run is stored: %v", name, err)
	}
}

// ran is a run that a person started, that ended in state and cost usd.
func (h ticketHarness) ran(state RunState, usd float64, sources ...RunSource) string {
	h.t.Helper()
	id := h.mustStart(false, sources...)
	h.is(id, state)
	h.spend(id, "success", usd)
	return id
}

func (h ticketHarness) is(id string, state RunState) {
	h.t.Helper()
	if _, err := h.r.pool.Exec(context.Background(), `UPDATE runs SET state = $2 WHERE id = $1`, id, string(state)); err != nil {
		h.t.Fatal(err)
	}
}

// spend records one call of a run, as the gateway does.
func (h ticketHarness) spend(runID, status string, usd float64) {
	h.t.Helper()
	ctx := context.Background()
	if _, err := h.r.pool.Exec(ctx, `
		INSERT INTO inference_usage (id, tenant_id, principal_id, principal_type, model_id, estimated_cost_usd, status, run_id)
		VALUES ($1, $2, 'p', 'AGENT', 'm', $3, $4, $5)`, uuid.NewString(), h.tenant, usd, status, runID); err != nil {
		h.t.Fatalf("insert usage: %v", err)
	}
	h.t.Cleanup(func() { _, _ = h.r.pool.Exec(ctx, `DELETE FROM inference_usage WHERE run_id = $1`, runID) })
}

func issueSource(n string) RunSource {
	return linkSource(RunSourceIssue, "github:github.com/o/r#"+n, true)
}

func TestPostgres_TicketLimit(t *testing.T) {
	h := newTicketHarness(t)
	one, two := issueSource("1"), issueSource("2")
	h.ran(RunStateCompleted, 6, one)
	h.ran(RunStateFailed, 5, one)

	// Without a limit nothing changes, whatever it costs.
	h.is(h.mustStart(true, one), RunStateCompleted)

	h.limit(10)
	h.mustRefuse("at the limit", one)
	h.mustStart(true, two)
	h.mustStart(true)
	// A person may go on, and a run of another tenant about the same issue is another ticket.
	h.is(h.mustStart(false, one), RunStateCompleted)
	other := newTicketHarness(t)
	other.limit(10)
	other.mustStart(true, one)
	other.mustStart(true, one)

	// A raised limit lets the next delivery through.
	h.limit(11.01)
	h.mustStart(true, one)
}

// The cost is every run's, also of one that was deleted, and every call's, also of one that failed or was cut off.
func TestPostgres_TicketLimitCountsAllCalls(t *testing.T) {
	h := newTicketHarness(t)
	issue := issueSource("1")
	h.limit(3)
	deleted := h.ran(RunStateCompleted, 1, issue)
	if _, err := h.r.pool.Exec(context.Background(), `UPDATE runs SET deleted_at = now() WHERE id = $1`, deleted); err != nil {
		t.Fatal(err)
	}
	last := h.ran(RunStateCompleted, 1, issue)
	h.is(h.mustStart(true, issue), RunStateTerminated)
	h.spend(last, "canceled", 0.75)
	h.spend(last, "provider_error", 0.25)
	h.mustRefuse("at the limit to the cent", issue)
}

// Tickets that become one are measured together: a run about both, and a pull request linked to its issue later.
func TestPostgres_TicketLimitOfMergedTickets(t *testing.T) {
	h := newTicketHarness(t)
	h.limit(10)
	one, two := issueSource("1"), issueSource("2")
	build := h.ran(RunStateCompleted, 6, one)
	h.ran(RunStateCompleted, 6, two)
	h.mustRefuse("a run about both", one, two)
	// The refused run did not join them.
	if chain := reread(t, h.r, build).LinkChainID; chain != "" {
		t.Errorf("the refused run left the chain %s behind", chain)
	}
	h.is(h.mustStart(true, one), RunStateCompleted)

	pr := linkSource(RunSourcePullRequest, "github:github.com/o/r#7", true)
	h.ran(RunStateCompleted, 5, pr)
	h.is(h.mustStart(true, pr), RunStateCompleted)
	observed := pr
	observed.Origin = RunSourceObserved
	if linkErr, err := h.r.LinkRunSources(context.Background(), h.tenant, build, []RunSource{observed}); err != nil || linkErr != nil {
		t.Fatalf("LinkRunSources: %v, link %v", err, linkErr)
	}
	h.mustRefuse("the pull request, with its issue", pr)
	h.mustRefuse("the issue, with its pull request", one)
}

// Of many deliveries at once for the last cent one starts. The next one can start when that run ended for less.
func TestPostgres_TicketLimitLastCent(t *testing.T) {
	h := newTicketHarness(t)
	issue := issueSource("1")
	h.limit(10)
	h.ran(RunStateCompleted, 4, issue)
	h.ran(RunStateCompleted, 5.99, issue)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var started []string
	for range 8 {
		wg.Go(func() {
			id, err := h.start(true, issue)
			mu.Lock()
			defer mu.Unlock()
			if _, held := errors.AsType[*TicketLimitError](err); err == nil {
				started = append(started, id)
			} else if !held {
				t.Errorf("start: %v", err)
			}
		})
	}
	wg.Wait()
	if len(started) != 1 {
		t.Fatalf("%d runs started for the last cent, want 1", len(started))
	}
	h.is(started[0], RunStateActive)
	h.mustRefuse("while that run works", issue)
	// It waits for a person's answer, so it holds no place any more.
	h.is(started[0], RunStateIdle)
	h.is(h.mustStart(true, issue), RunStateFailed)
}

// While the ticket's runs cannot be found, a start under a limit is refused for now and not as over the limit.
func TestPostgres_TicketLimitUnknownTicket(t *testing.T) {
	h := newTicketHarness(t)
	run := Run{ID: uuid.NewString(), TenantID: h.tenant, StartedBy: &StartedByTrigger{TriggerID: "t"}}
	lost := errors.New("lock tenant links: canceling statement")
	if err := h.r.refuseOverTicketLimit(context.Background(), run, lost); err != nil {
		t.Errorf("without a limit: %v", err)
	}
	h.limit(1)
	if err := h.r.refuseOverTicketLimit(context.Background(), run, lost); !errors.Is(err, errTicketUnknown) || !errors.Is(err, lost) {
		t.Errorf("under a limit: %v, want errTicketUnknown", err)
	}
	run.StartedBy = nil
	if err := h.r.refuseOverTicketLimit(context.Background(), run, lost); err != nil {
		t.Errorf("a person's start: %v", err)
	}
}

// The refusal reaches keelgate-triggers as a conflict with a reason. A ticket that could not be found is a fault to try again.
func TestStartRunError_TicketLimit(t *testing.T) {
	apiErr, logged := startRunError(errors.Join(errors.New("create run"), &TicketLimitError{LimitUSD: 20}))
	if apiErr.StatusCode != 409 || apiErr.Details["reason"] != "ticket_limit" || !strings.Contains(apiErr.Message, "$20.00") || logged != nil {
		t.Errorf("error = %+v, logged %v", apiErr, logged)
	}
	if apiErr, _ := startRunError(errTicketUnknown); apiErr.StatusCode != 500 {
		t.Errorf("an unknown ticket = %d, want 500", apiErr.StatusCode)
	}
}
