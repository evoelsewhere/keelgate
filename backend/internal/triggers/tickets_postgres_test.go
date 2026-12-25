package triggers

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// ticketEvent is a delivery's view of one issue at second sec.
func ticketEvent(sec int, added, removed string, labels ...string) integrations.Ticket {
	return integrations.Ticket{
		Object: integrations.Object{Provider: "github", Instance: "github.com", Kind: integrations.ObjectIssue, Path: "acme/api#7", Linkable: true},
		Title:  "Retry the upload", URL: "https://github.com/acme/api/issues/7", Labels: labels, Added: added, Removed: removed,
		UpdatedAt: time.Date(2026, 12, 1, 10, 0, sec, 0, time.UTC), HearsLabels: true,
	}
}

// storedLabels reads the ticket's labels as "name@second", "name" for one whose time is not known. known is false for labels
// that are not known, and nil labels with known true stand for no record.
func storedLabels(t *testing.T, r *postgresRepository, tenant string) (labels []string, known bool) {
	t.Helper()
	var stored []ticketLabel
	err := r.pool.QueryRow(context.Background(), `SELECT labels FROM trigger_tickets WHERE tenant_id = $1`, tenant).Scan(&stored)
	if err == pgx.ErrNoRows {
		return nil, true
	}
	if err != nil {
		t.Fatalf("read labels: %v", err)
	}
	labels = []string{}
	for _, l := range stored {
		if l.Since == nil {
			labels = append(labels, l.Name)
		} else {
			labels = append(labels, fmt.Sprintf("%s@%d", l.Name, l.Since.Second()))
		}
	}
	return labels, stored != nil
}

func ticketRepo(t *testing.T) (*postgresRepository, string) {
	t.Helper()
	r, tenant := testRepo(t)
	t.Cleanup(func() {
		_, _ = r.pool.Exec(context.Background(), `DELETE FROM trigger_tickets WHERE tenant_id = $1`, tenant)
	})
	return r, tenant
}

// What the labels of a ticket are after deliveries, in the order they arrive.
func TestPostgres_RecordTicket(t *testing.T) {
	comment := func(sec int, labels ...string) integrations.Ticket {
		e := ticketEvent(sec, "", "", labels...)
		e.HearsLabels = false
		return e
	}
	for name, tc := range map[string]struct {
		events []integrations.Ticket
		want   []string
	}{
		"a label set":                         {[]integrations.Ticket{ticketEvent(1, "stage:spec", "", "stage:spec")}, []string{"stage:spec@1"}},
		"a label that was there before":       {[]integrations.Ticket{ticketEvent(1, "", "", "stage:spec")}, []string{"stage:spec"}},
		"a removed label goes":                {[]integrations.Ticket{ticketEvent(1, "stage:spec", "", "bug", "stage:spec"), ticketEvent(2, "", "stage:spec", "bug")}, []string{"bug"}},
		"the last label goes":                 {[]integrations.Ticket{ticketEvent(1, "bug", "", "bug"), ticketEvent(2, "", "bug")}, []string{}},
		"since stays over another change":     {[]integrations.Ticket{ticketEvent(1, "stage:spec", "", "stage:spec"), ticketEvent(5, "", "", "stage:spec")}, []string{"stage:spec@1"}},
		"a missed change comes to light":      {[]integrations.Ticket{ticketEvent(1, "stage:spec", "", "stage:spec"), ticketEvent(9, "", "", "stage:build")}, []string{"stage:build"}},
		"a late delivery changes nothing":     {[]integrations.Ticket{ticketEvent(5, "stage:build", "", "stage:build"), ticketEvent(1, "stage:spec", "", "stage:spec")}, []string{"stage:build@5"}},
		"a repeated delivery changes nothing": {[]integrations.Ticket{ticketEvent(1, "a", "", "a"), ticketEvent(2, "b", "", "a", "b"), ticketEvent(1, "a", "", "a")}, []string{"a@1", "b@2"}},
		"a swap in one second":                {[]integrations.Ticket{ticketEvent(1, "a", "", "a"), ticketEvent(3, "", "a"), ticketEvent(3, "b", "", "b")}, []string{"b@3"}},
		"the same swap, the other way round":  {[]integrations.Ticket{ticketEvent(1, "a", "", "a"), ticketEvent(3, "b", "", "b"), ticketEvent(3, "", "a")}, []string{"b@3"}},
		"opened with a label, label first":    {[]integrations.Ticket{ticketEvent(1, "a", "", "a"), ticketEvent(1, "", "", "a")}, []string{"a@1"}},
		"opened with a label, opened first":   {[]integrations.Ticket{ticketEvent(1, "", "", "a"), ticketEvent(1, "a", "", "a")}, []string{"a@1"}},
		"a comment starts no record":          {[]integrations.Ticket{comment(1, "stage:spec")}, nil},
		"a comment corrects a record":         {[]integrations.Ticket{ticketEvent(1, "a", "", "a"), comment(2, "b")}, []string{"b"}},
	} {
		t.Run(name, func(t *testing.T) {
			r, tenant := ticketRepo(t)
			s := seedSource(t, r, tenant)
			for i, e := range tc.events {
				if err := r.RecordTicket(context.Background(), tenant, s.ID, e); err != nil {
					t.Fatalf("event %d: %v", i, err)
				}
			}
			if got, known := storedLabels(t, r, tenant); !known || !slices.Equal(got, tc.want) || (got == nil) != (tc.want == nil) {
				t.Errorf("labels = %v (known %v), want %v", got, known, tc.want)
			}
		})
	}
}

// A source that was off or is gone leaves its labels unknown until the next event that hears label changes.
func TestPostgres_TicketLabelsForgotten(t *testing.T) {
	r, tenant := ticketRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	record := func(e integrations.Ticket) {
		t.Helper()
		if err := r.RecordTicket(ctx, tenant, s.ID, e); err != nil {
			t.Fatalf("RecordTicket: %v", err)
		}
	}
	turn := func(on bool) {
		t.Helper()
		s.Enabled = on
		if err := r.UpdateSource(ctx, s); err != nil {
			t.Fatalf("UpdateSource: %v", err)
		}
		s, _ = r.GetSource(ctx, tenant, s.ID)
	}
	expect := func(when string, wantKnown bool, want ...string) {
		t.Helper()
		if got, known := storedLabels(t, r, tenant); known != wantKnown || !slices.Equal(got, want) {
			t.Errorf("%s: labels = %v (known %v), want %v (known %v)", when, got, known, want, wantKnown)
		}
	}
	record(ticketEvent(1, "a", "", "a"))
	s.Name += "-renamed"
	turn(true)
	expect("renamed", true, "a@1")
	turn(false)
	expect("off", false)
	turn(true)
	expect("on again", false)
	record(ticketEvent(0, "a", "", "a"))
	expect("an old delivery", false)
	comment := ticketEvent(2, "", "", "a")
	comment.HearsLabels = false
	record(comment)
	expect("a comment", false)
	record(ticketEvent(3, "", "", "b"))
	expect("the next event", true, "b")
	if err := r.DeleteSource(ctx, tenant, s.ID); err != nil {
		t.Fatalf("DeleteSource: %v", err)
	}
	expect("removed", false)
}

// Two first deliveries about one ticket at once end in one record with both labels.
func TestPostgres_RecordTicket_AtOnce(t *testing.T) {
	r, tenant := ticketRepo(t)
	s := seedSource(t, r, tenant)
	errs := make(chan error, 2)
	for _, e := range []integrations.Ticket{ticketEvent(1, "a", "", "a", "b"), ticketEvent(1, "b", "", "a", "b")} {
		go func() {
			errs <- r.InTransaction(context.Background(), func(ctx context.Context) error {
				err := r.RecordTicket(ctx, tenant, s.ID, e)
				time.Sleep(50 * time.Millisecond)
				return err
			})
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatalf("RecordTicket: %v", err)
		}
	}
	got, _ := storedLabels(t, r, tenant)
	if slices.Sort(got); !slices.Equal(got, []string{"a@1", "b@1"}) {
		t.Errorf("labels = %v, want both with their time", got)
	}
}

// A ticket goes with the payloads' retention, unless a run holds it.
func TestPostgres_PurgeTickets(t *testing.T) {
	r, tenant := ticketRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	agent, run := uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		_, _ = r.pool.Exec(ctx, `DELETE FROM runs WHERE tenant_id = $1`, tenant)
		_, _ = r.pool.Exec(ctx, `DELETE FROM agent_types WHERE tenant_id = $1`, tenant)
	})
	for path, days := range map[string]int{"acme/api#1": 40, "acme/api#2": 40, "acme/api#3": 2} {
		e := ticketEvent(1, "", "")
		e.Object.Path = path
		if err := r.RecordTicket(ctx, tenant, s.ID, e); err != nil {
			t.Fatalf("RecordTicket: %v", err)
		}
		if _, err := r.pool.Exec(ctx, `UPDATE trigger_tickets SET heard_at = now() - make_interval(days => $3) WHERE tenant_id = $1 AND object_key = $2`,
			tenant, e.Object.Key(), days); err != nil {
			t.Fatalf("backdate: %v", err)
		}
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO agent_types (id, tenant_id, name, slug) VALUES ($1, $2, 'a', $1)`, []any{agent, tenant}},
		{`INSERT INTO runs (id, tenant_id, agent_type_id) VALUES ($1, $2, $3)`, []any{run, tenant, agent}},
		{`INSERT INTO run_objects (tenant_id, object_key, run_id, provider, kind, linkable, origin) VALUES ($1, 'github:github.com/acme/api#2', $2, 'github', 'issue', true, 'direct')`, []any{tenant, run}},
	} {
		if _, err := r.pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("seed a run: %v", err)
		}
	}
	if _, err := r.PurgeTickets(ctx, DefaultPayloadRetentionDays); err != nil {
		t.Fatalf("PurgeTickets: %v", err)
	}
	rows, err := r.pool.Query(ctx, `SELECT object_key FROM trigger_tickets WHERE tenant_id = $1 ORDER BY 1`, tenant)
	if err != nil {
		t.Fatalf("read tickets: %v", err)
	}
	left, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if want := []string{"github:github.com/acme/api#2", "github:github.com/acme/api#3"}; err != nil || !slices.Equal(left, want) {
		t.Errorf("left = %v, %v, want %v", left, err, want)
	}
}
