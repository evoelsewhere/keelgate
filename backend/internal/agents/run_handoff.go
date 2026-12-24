package agents

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// triggerKindEvent is the kind of a trigger on platform events.
const triggerKindEvent = "event"

// maxHandoffRuns caps the runs one read of the handoffs of a page looks at.
const maxHandoffRuns = 1000

// RunHandoff is a run that went on with the work of an earlier run in its link chain.
type RunHandoff struct {
	RunID     string    `json:"run_id"`
	AgentSlug string    `json:"agent_slug"`
	AgentName string    `json:"agent_name"`
	State     RunState  `json:"state"`
	CreatedAt time.Time `json:"created_at"`
}

// handedOver reports whether an agent's work started the run and no person did: a platform event, or a delivery
// that a GitHub App caused, as when an agent sets a label.
func (t *StartedByTrigger) handedOver() bool {
	switch {
	case t == nil:
		return false
	case t.TriggerKind == triggerKindEvent:
		return true
	default:
		return t.Sender != nil && t.Sender.Provider == string(RunSourceProviderGitHub) && strings.HasSuffix(t.Sender.Name, "[bot]")
	}
}

// sameDelivery reports whether one event started both runs, as when two triggers match one label. They work side by side.
func sameDelivery(a, b *Run) bool {
	return a.StartedBy != nil && b.StartedBy != nil && a.StartedBy.DeliveryID != "" && a.StartedBy.DeliveryID == b.StartedBy.DeliveryID
}

// handoffsAfter returns the runs of chain that went on with the work of run, oldest first. The first later run that
// a person or a schedule started begins new work and ends the list. chain is in start order.
func handoffsAfter(run *Run, chain []Run) []RunHandoff {
	var out []RunHandoff
	for i := range chain {
		next := &chain[i]
		if next.ID == run.ID || cmp.Or(next.CreatedAt.Compare(run.CreatedAt), cmp.Compare(next.ID, run.ID)) < 0 {
			continue
		}
		if !next.HandedOver {
			break
		}
		if sameDelivery(run, next) {
			continue
		}
		out = append(out, RunHandoff{RunID: next.ID, AgentSlug: next.AgentSlug, AgentName: next.AgentName, State: next.State, CreatedAt: next.CreatedAt})
	}
	return out
}

// addHandoffs sets HandedTo on each run of a page. It reads the chains under the caller's scope without the page's
// agent filter, since the agents that went on are others.
func (s *RunService) addHandoffs(ctx context.Context, tenantID string, scope RunScope, runs []Run) error {
	var ids []string
	var since time.Time
	for _, r := range runs {
		if r.LinkChainID == "" {
			continue
		}
		if !slices.Contains(ids, r.LinkChainID) {
			ids = append(ids, r.LinkChainID)
		}
		if since.IsZero() || r.CreatedAt.Before(since) {
			since = r.CreatedAt
		}
	}
	if s.chains == nil || len(ids) == 0 {
		return nil
	}
	scope.OnlyAgentTypeIDs = nil
	found, err := s.chains.linkChainsRuns(ctx, tenantID, ids, scope, since, maxHandoffRuns)
	if err != nil {
		return err
	}
	chains := make(map[string][]Run, len(ids))
	for _, r := range found {
		chains[r.LinkChainID] = append(chains[r.LinkChainID], r)
	}
	for i := range runs {
		if runs[i].LinkChainID != "" {
			runs[i].HandedTo = handoffsAfter(&runs[i], chains[runs[i].LinkChainID])
		}
	}
	return nil
}

// linkChainsRuns returns up to limit of the chains' runs in scope that were created at since or later, oldest first.
func (r *PostgresRepository) linkChainsRuns(ctx context.Context, tenantID string, chainIDs []string, scope RunScope, since time.Time, limit int) ([]Run, error) {
	query, args := appendScope(selectRunRow+` WHERE r.tenant_id=$1 AND r.link_chain_id = ANY($2::uuid[]) AND r.created_at >= $3 AND r.deleted_at IS NULL`,
		[]any{tenantID, chainIDs, since}, scope)
	args = append(args, limit)
	query += fmt.Sprintf(" ORDER BY r.created_at, r.id LIMIT $%d", len(args))
	return r.collectRunRows(ctx, query, args)
}
