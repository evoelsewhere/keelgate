package triggers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// What deliveries say about issues and pull requests: the title and the labels. A payload is purged, and reading every
// stored one for a view would be slow, so each delivery leaves this behind when it arrives.

// The bounds of what one delivery may store about a ticket.
const (
	maxTicketTitleRunes = 300
	maxTicketURLBytes   = 2048
	maxTicketLabels     = 100
	maxTicketLabelRunes = 100
)

// ticketLabel is a label of a ticket as trigger_tickets stores it.
type ticketLabel struct {
	Name string `json:"name"`
	// Since is when the label was set, nil when the event that set it was not seen.
	Since *time.Time `json:"since,omitempty"`
}

// ticketOf reads the ticket a delivery is about, nil for none. doc is the decoded payload.
func ticketOf(adapter SourceAdapter, eventType string, doc any) *integrations.Ticket {
	reader, ok := adapter.(integrations.TicketReader)
	if !ok || doc == nil {
		return nil
	}
	t, ok := reader.Ticket(eventType, doc)
	if !ok {
		return nil
	}
	t.Title = clampRunes(t.Title, maxTicketTitleRunes)
	if len(t.URL) > maxTicketURLBytes || !agentsclient.ValidEventLink(t.URL) {
		t.URL = ""
	}
	t.Labels = slices.Clone(t.Labels[:min(len(t.Labels), maxTicketLabels)])
	for i := range t.Labels {
		t.Labels[i] = clampRunes(t.Labels[i], maxTicketLabelRunes)
	}
	t.Added, t.Removed = clampRunes(t.Added, maxTicketLabelRunes), clampRunes(t.Removed, maxTicketLabelRunes)
	return &t
}

// recordTicket stores what a delivery says about its ticket, in the delivery's transaction. A failure is logged and does
// not cost the delivery its fires.
func (s *Service) recordTicket(ctx context.Context, d *Delivery, t *integrations.Ticket) {
	if t == nil {
		return
	}
	if err := s.repo.InSavepoint(ctx, func(ctx context.Context) error { return s.repo.RecordTicket(ctx, d.TenantID, d.SourceID, *t) }); err != nil {
		s.logger.Error(ctx, "could not store what a delivery says about its ticket",
			logging.Field{Key: "delivery_id", Value: d.ID}, logging.Field{Key: "error", Value: err.Error()})
	}
}

// labelsAfter is the ticket's labels after a delivery. before are the stored ones, nil when they are not known, and
// changedAt is the provider's time they are from.
func labelsAfter(before []ticketLabel, changedAt time.Time, t integrations.Ticket) []ticketLabel {
	names := t.Labels
	if before != nil && t.UpdatedAt.Equal(changedAt) {
		// The provider counts in seconds. Two events of one second may arrive in either order, so each counts for the label
		// it names and not for the others.
		names = make([]string, 0, len(before)+1)
		for _, l := range before {
			names = append(names, l.Name)
		}
		if t.Added != "" {
			names = append(names, t.Added)
		}
		names = slices.DeleteFunc(names, func(n string) bool { return n == t.Removed })
	}
	out := make([]ticketLabel, 0, len(names))
	for _, n := range names {
		if slices.ContainsFunc(out, func(l ticketLabel) bool { return l.Name == n }) {
			continue
		}
		l := ticketLabel{Name: n}
		if i := slices.IndexFunc(before, func(b ticketLabel) bool { return b.Name == n }); i >= 0 {
			l.Since = before[i].Since
		}
		if n == t.Added {
			l.Since = &t.UpdatedAt
		}
		out = append(out, l)
	}
	return out
}

// RecordTicket stores the ticket as the delivery describes it. A delivery older than the stored state changes nothing, and
// one of a kind that does not hear label changes starts no record. Deliveries about one ticket follow each other.
func (r *postgresRepository) RecordTicket(ctx context.Context, tenantID, sourceID string, t integrations.Ticket) error {
	key := t.Object.Key()
	if t.HearsLabels {
		tag, err := r.pool.Exec(ctx, `
			INSERT INTO trigger_tickets (tenant_id, object_key, source_id, title, url, labels, changed_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (tenant_id, object_key) DO NOTHING`,
			tenantID, key, sourceID, t.Title, t.URL, labelsAfter(nil, time.Time{}, t), t.UpdatedAt)
		if err != nil {
			return fmt.Errorf("insert ticket: %w", err)
		}
		if tag.RowsAffected() == 1 {
			return nil
		}
	}
	var labels []ticketLabel
	var changedAt time.Time
	err := r.pool.QueryRow(ctx, `SELECT labels, changed_at FROM trigger_tickets WHERE tenant_id = $1 AND object_key = $2 FOR UPDATE`,
		tenantID, key).Scan(&labels, &changedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read ticket: %w", err)
	}
	if t.UpdatedAt.Before(changedAt) || (labels == nil && !t.HearsLabels) {
		return nil
	}
	if _, err = r.pool.Exec(ctx, `
		UPDATE trigger_tickets SET source_id = $3, title = $4, url = $5, labels = $6, changed_at = $7, heard_at = now()
		WHERE  tenant_id = $1 AND object_key = $2`,
		tenantID, key, sourceID, t.Title, t.URL, labelsAfter(labels, changedAt, t), t.UpdatedAt); err != nil {
		return fmt.Errorf("update ticket: %w", err)
	}
	return nil
}

// forgetTicketLabels makes the labels a source told of unknown. It goes with turning the source on or off and with its
// removal: what changed while it did not listen is never sent again.
func (r *postgresRepository) forgetTicketLabels(ctx context.Context, sourceID string) error {
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_tickets SET labels = NULL WHERE source_id = $1 AND labels IS NOT NULL`, sourceID); err != nil {
		return fmt.Errorf("forget the labels of tickets: %w", err)
	}
	return nil
}

// PurgeTickets forgets the tickets that no run holds and that nothing was heard of within the tenant's payload retention.
// run_objects belongs to keelgate-agents.
func (r *postgresRepository) PurgeTickets(ctx context.Context, defaultDays int) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
		DELETE FROM trigger_tickets t
		WHERE  t.heard_at < now() - make_interval(days => COALESCE(
		           (SELECT payload_days FROM trigger_retention_settings WHERE tenant_id = t.tenant_id), $1::int))
		  AND  NOT EXISTS (SELECT 1 FROM run_objects o WHERE o.tenant_id = t.tenant_id AND o.object_key = t.object_key)`, defaultDays)
	if err != nil {
		return 0, fmt.Errorf("purge tickets: %w", err)
	}
	return tag.RowsAffected(), nil
}
