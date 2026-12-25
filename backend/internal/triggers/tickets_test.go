package triggers

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

const labeledIssue = `{"action":"labeled","label":{"name":"stage:build"},"sender":{"login":"ana"},"repository":{"html_url":"https://github.com/acme/api"},
	"issue":{"number":7,"title":"Retry","html_url":"https://github.com/acme/api/issues/7","updated_at":"2026-12-01T10:00:00Z","labels":[{"name":"stage:build"}]}}`

// An arrival leaves its ticket behind, also when no trigger listens, and a ticket that cannot be stored costs no fire.
func TestIngest_RecordsTicket(t *testing.T) {
	svc, deps := newTestService(t)
	src := mustSource(t, deps.sources)
	body := []byte(labeledIssue)
	h := sign(src.Secret, body)
	h.Set("X-GitHub-Event", "issues")
	if out, err := svc.Ingest(context.Background(), src.ID, h, body); err != nil || out.Outcome != IngestAccepted {
		t.Fatalf("Ingest = %+v, %v", out, err)
	}
	if got := deps.repo.tickets; len(got) != 1 || got[0].Object.Key() != "github:github.com/acme/api#7" || got[0].Title != "Retry" || len(got[0].Labels) != 1 {
		t.Fatalf("tickets = %+v, want the issue", got)
	}

	deps.repo.ticketErr = errors.New("database busy")
	body = []byte(strings.Replace(labeledIssue, "Retry", "Another", 1))
	h = sign(src.Secret, body)
	h.Set("X-GitHub-Event", "issues")
	h.Set("X-GitHub-Delivery", "second")
	if out, err := svc.Ingest(context.Background(), src.ID, h, body); err != nil || out.Outcome != IngestAccepted {
		t.Errorf("Ingest with a failed ticket = %+v, %v, want it accepted", out, err)
	}
}

func TestTicketOf_Bounds(t *testing.T) {
	long := integrations.Ticket{Title: strings.Repeat("t", 1000), URL: "javascript:alert(1)", Labels: make([]string, 500), Added: strings.Repeat("l", 1000)}
	got := ticketOf(ticketAdapter{ticket: long}, "issues", map[string]any{})
	if len([]rune(got.Title)) != maxTicketTitleRunes || got.URL != "" || len(got.Labels) != maxTicketLabels || len([]rune(got.Added)) != maxTicketLabelRunes {
		t.Errorf("ticket = %d title, %q, %d labels, %d added", len(got.Title), got.URL, len(got.Labels), len(got.Added))
	}
	if ticketOf(ticketAdapter{ticket: long}, "issues", nil) != nil || ticketOf(&genericAdapter{}, "issues", map[string]any{}) != nil {
		t.Error("a delivery with no document or no reader has a ticket")
	}
}

type ticketAdapter struct {
	SourceAdapter
	ticket integrations.Ticket
}

func (a ticketAdapter) Ticket(string, any) (integrations.Ticket, bool) { return a.ticket, true }
