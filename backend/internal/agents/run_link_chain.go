package agents

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// The run chain view.

// maxLinkChainRuns caps the runs one link chain read returns.
const maxLinkChainRuns = 100

// LinkChain is a run's link chain as the run page shows it.
type LinkChain struct {
	// Runs are the chain's runs the caller may read, oldest first, with their usage. The open run is always one of them.
	Runs []Run `json:"runs"`
	// LinkedBy is the label of the object the chain started from, nil when unknown.
	LinkedBy *string `json:"linked_by"`
	// Total is what the chain's runs that the caller may read cost together, also those past the cap of Runs.
	Total LinkChainTotal `json:"total"`
}

// LinkChainTotal sums the runs of a link chain that the caller may read.
type LinkChainTotal struct {
	CostUSD float64 `json:"cost_usd"`
	Runs    int     `json:"runs"`
	// OthersHidden reports runs of the chain that the caller may not read. What they cost is not told.
	OthersHidden bool `json:"others_hidden"`
}

// linkChainReader is the storage the link chain read uses.
type linkChainReader interface {
	// linkChainRuns returns up to limit of the chain's runs in scope, oldest first, and the chain's label.
	linkChainRuns(ctx context.Context, tenantID, chainID string, scope RunScope, limit int) ([]Run, string, error)
	// linkChainRunIDs returns the ids of all of the chain's runs in scope, and how many runs the chain has.
	linkChainRunIDs(ctx context.Context, tenantID, chainID string, scope RunScope) (ids []string, all int, err error)
	// linkChainsRuns returns up to limit of the chains' runs in scope that were created at since or later, oldest first.
	linkChainsRuns(ctx context.Context, tenantID string, chainIDs []string, scope RunScope, since time.Time, limit int) ([]Run, error)
}

// SetLinkChainReader installs the storage the link chain read uses. When unset, the read is ErrNotFound.
func (s *RunService) SetLinkChainReader(r linkChainReader) { s.chains = r }

// LinkChain returns the runs of the run's link chain that the caller may read, under the run list's scope,
// each with its usage. A run in no chain returns just that run.
func (s *RunService) LinkChain(ctx context.Context, runID string) (LinkChain, error) {
	ctx, span := agentsTracer.Start(ctx, "agents.LinkChain", trace.WithAttributes(observability.RunIDKey.String(runID)))
	defer span.End()
	if s.chains == nil {
		return LinkChain{}, ErrNotFound
	}
	run, _, err := s.loadRunForAction(ctx, runID, "read")
	if err != nil {
		return LinkChain{}, err
	}
	out := LinkChain{Runs: []Run{*run}}
	ids, all := []string{run.ID}, 1
	if run.LinkChainID != "" {
		span.SetAttributes(observability.LinkChainIDKey.String(run.LinkChainID))
		scope, scopeErr := s.readableRunScope(ctx, run.TenantID)
		if scopeErr != nil {
			observability.RecordFailure(span, scopeErr, errSpanRunScope)
			return LinkChain{}, scopeErr
		}
		if out, err = s.readLinkChain(ctx, run, scope); err != nil {
			observability.RecordFailure(span, err, errSpanReadLinkChain)
			return LinkChain{}, err
		}
		if ids, all, err = s.chains.linkChainRunIDs(ctx, run.TenantID, run.LinkChainID, scope); err != nil {
			observability.RecordFailure(span, err, errSpanReadLinkChain)
			return LinkChain{}, err
		}
		// A run that is in the list is in the total, whichever of the two reads saw it.
		for _, r := range out.Runs {
			ids = append(ids, r.ID)
		}
		slices.Sort(ids)
		ids = slices.Compact(ids)
	}
	// One query covers the usage of every run, as on the run list, so the rows add up to the total.
	usage, err := s.repo.RunUsageTotals(ctx, run.TenantID, ids)
	if err != nil {
		observability.RecordFailure(span, err, errSpanLinkChainUsage)
		return LinkChain{}, fmt.Errorf("link chain usage: %w", err)
	}
	for i := range out.Runs {
		out.Runs[i].Usage = usage[out.Runs[i].ID]
	}
	out.Total = LinkChainTotal{Runs: len(ids), OthersHidden: all > len(ids)}
	for _, id := range ids {
		out.Total.CostUSD += usage[id].CostUSD
	}
	return out, nil
}

// readLinkChain reads the chain of run under the caller's run list scope.
func (s *RunService) readLinkChain(ctx context.Context, run *Run, scope RunScope) (LinkChain, error) {
	runs, label, err := s.chains.linkChainRuns(ctx, run.TenantID, run.LinkChainID, scope, maxLinkChainRuns)
	if err != nil {
		return LinkChain{}, err
	}
	// The open run stays in the chain past the cap, in start order.
	if !slices.ContainsFunc(runs, func(r Run) bool { return r.ID == run.ID }) {
		runs = append(runs, *run)
		slices.SortStableFunc(runs, func(a, b Run) int {
			return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
		})
	}
	for i := range runs {
		if runs[i].ID == run.ID {
			runs[i].HandedTo = handoffsAfter(run, runs)
		}
	}
	out := LinkChain{Runs: runs}
	if label != "" {
		out.LinkedBy = &label
	}
	return out, nil
}

// linkChainRuns reads the chain's runs as list rows under scope, and the label of the first
// direct linkable source of the chain's earliest run that is not deleted. The label is read
// across the whole chain: sources are tenant-wide (run linking PRD, PD6).
func (r *PostgresRepository) linkChainRuns(ctx context.Context, tenantID, chainID string, scope RunScope, limit int) ([]Run, string, error) {
	query, args := appendScope(selectRunRow+` WHERE r.tenant_id=$1 AND r.link_chain_id=$2::uuid AND r.deleted_at IS NULL`,
		[]any{tenantID, chainID}, scope)
	args = append(args, limit)
	query += fmt.Sprintf(" ORDER BY r.created_at, r.id LIMIT $%d", len(args))
	runs, err := r.collectRunRows(ctx, query, args)
	if err != nil {
		return nil, "", err
	}
	var raw []byte
	err = r.pool.QueryRow(ctx, `SELECT sources FROM runs WHERE tenant_id=$1 AND link_chain_id=$2::uuid AND deleted_at IS NULL ORDER BY created_at, id LIMIT 1`,
		tenantID, chainID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return runs, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("read link chain start: %w", err)
	}
	var sources []RunSource
	if err := json.Unmarshal(raw, &sources); err != nil {
		return nil, "", fmt.Errorf("decode link chain start: %w", err)
	}
	return runs, chainLabel(sources), nil
}

// linkChainRunIDs reads both in one statement, so a run that starts meanwhile does not read as a hidden one.
func (r *PostgresRepository) linkChainRunIDs(ctx context.Context, tenantID, chainID string, scope RunScope) (ids []string, all int, err error) {
	readable, args := appendScope(`SELECT r.id FROM runs r JOIN agent_types at ON at.id = r.agent_type_id
		WHERE r.tenant_id=$1 AND r.link_chain_id=$2::uuid AND r.deleted_at IS NULL`, []any{tenantID, chainID}, scope)
	err = r.pool.QueryRow(ctx, `WITH readable AS (`+readable+`)
		SELECT COALESCE(array_agg(id), '{}'),
		       (SELECT count(*) FROM runs WHERE tenant_id=$1 AND link_chain_id=$2::uuid AND deleted_at IS NULL)
		FROM readable`, args...).Scan(&ids, &all)
	if err != nil {
		return nil, 0, fmt.Errorf("read the ids of the link chain: %w", err)
	}
	return ids, all, nil
}

// collectRunRows reads the list rows of a selectRunRow query on link chains.
func (r *PostgresRepository) collectRunRows(ctx context.Context, query string, args []any) ([]Run, error) {
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query link chain runs: %w", err)
	}
	runs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Run, error) {
		run, scanErr := scanRunRow(row)
		if scanErr != nil {
			return Run{}, scanErr
		}
		return *run, nil
	})
	if err != nil {
		return nil, fmt.Errorf("read link chain runs: %w", err)
	}
	return runs, nil
}

// chainLabel is the label of the first source that is direct and has a linkable object, "" for none.
func chainLabel(sources []RunSource) string {
	for _, s := range sources {
		if originOrDirect(s.Origin) == RunSourceDirect && s.Object != nil && s.Object.Linkable {
			return s.Label
		}
	}
	return ""
}

// handleLinkChain handles GET /api/v1/runs/{id}/link-chain.
func (c *Controller) handleLinkChain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	chain, err := c.runs.LinkChain(ctx, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		api.ErrorResponse(ctx, w, c.logger, api.NotFoundError(api.ErrCodeResourceNotFound, "run not found", nil), nil)
		return
	}
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to read the run's link chain", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, chain)
}
