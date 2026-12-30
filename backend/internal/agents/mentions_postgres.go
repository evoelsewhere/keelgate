package agents

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// mentionObjectFilter narrows the objects: one by its key, or those whose key, reference or label holds Text.
type mentionObjectFilter struct {
	Key, Text string
	Limit     int
}

// mentionObject is an issue or pull request as a run holds it.
type mentionObject struct {
	key      string
	kind     integrations.ObjectKind
	ref, url string
	label    string
}

// cleanOr is the first of values that holds something once cleaned.
func cleanOr(values ...string) string {
	for _, v := range values {
		if c := sessionmanager.CleanField(v); c != "" {
			return c
		}
	}
	return ""
}

// ListMentionObjects returns the issues and pull requests of the runs of scope, those of newer runs first.
func (r *PostgresRepository) ListMentionObjects(ctx context.Context, tenantID string, scope RunScope, f mentionObjectFilter) ([]mentionObject, error) {
	query := `
		SELECT DISTINCT ON (o.object_key) o.object_key, o.kind, COALESCE(o.ref, '') AS ref,
		       COALESCE(s.src->>'url', '') AS url, COALESCE(s.src->>'label', '') AS label, r.created_at
		FROM run_objects o
		JOIN runs r ON r.id = o.run_id AND r.tenant_id = o.tenant_id
		JOIN agent_types at ON at.id = r.agent_type_id
		LEFT JOIN LATERAL (
		    SELECT e AS src FROM jsonb_array_elements(r.sources) e WHERE e->'object'->>'key' = o.object_key LIMIT 1) s ON true
		WHERE o.tenant_id = $1 AND r.deleted_at IS NULL AND o.kind IN ('issue', 'pull_request')`
	args := []any{tenantID}
	if f.Key != "" {
		args = append(args, f.Key)
		query += fmt.Sprintf(" AND o.object_key = $%d", len(args))
	}
	if f.Text != "" {
		args = append(args, "%"+likeEscaper.Replace(f.Text)+"%")
		query += fmt.Sprintf(" AND (o.object_key ILIKE $%[1]d OR o.ref ILIKE $%[1]d OR s.src->>'label' ILIKE $%[1]d)", len(args))
	}
	query, args = appendScope(query, args, scope)
	args = append(args, f.Limit)
	query = fmt.Sprintf(`SELECT object_key, kind, ref, url, label FROM (%s ORDER BY o.object_key, r.created_at DESC) held
		ORDER BY created_at DESC, object_key LIMIT $%d`, query, len(args))

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list mention objects: %w", err)
	}
	defer rows.Close()
	var out []mentionObject
	for rows.Next() {
		var o mentionObject
		var kind string
		if err := rows.Scan(&o.key, &kind, &o.ref, &o.url, &o.label); err != nil {
			return nil, fmt.Errorf("scan mention object: %w", err)
		}
		o.kind = integrations.ObjectKind(kind)
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list mention objects: %w", err)
	}
	return out, nil
}

// FirstRunMessage is the content of the run's first message, "" when it has none, and whether its messages and events
// were deleted.
func (r *PostgresRepository) FirstRunMessage(ctx context.Context, runID string) (content string, recordDeleted bool, err error) {
	err = r.pool.QueryRow(ctx, `
		SELECT COALESCE((SELECT e.payload->>'content' FROM run_events e
		                 WHERE e.run_id = r.id AND e.event_type IN ($2, $3) ORDER BY e.sequence_no LIMIT 1), ''), r.record_deleted_at IS NOT NULL
		FROM   runs r WHERE r.id = $1`,
		runID, eventHumanMessage, eventTriggerMessage).Scan(&content, &recordDeleted)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read the run's first message: %w", err)
	}
	return content, recordDeleted, nil
}
