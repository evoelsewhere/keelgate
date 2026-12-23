package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// A connection or MCP server added in the console cannot be deleted while a
// live agent uses it (docs/adr/2026-12-23-console-connections-tools-and-clients.md,
// section 6). A delete holds the tenant's console lock; a save of an agent or
// environment shares it, so that each sees the other.

// ErrAttachmentDeleted refuses a save that refers to a connection or MCP server
// deleted while the save ran.
var ErrAttachmentDeleted = errors.New("deleted while this was saved")

// attachmentDeleted names the item of an ErrAttachmentDeleted.
type attachmentDeleted struct{ what, name string }

func (e *attachmentDeleted) Error() string {
	return fmt.Sprintf("the %s %q was %v", e.what, e.name, ErrAttachmentDeleted)
}

func (e *attachmentDeleted) Unwrap() error { return ErrAttachmentDeleted }

// inUseError refuses a delete and holds the live agents that use the item.
type inUseError struct{ Agents []AgentType }

func (e *inUseError) Error() string { return fmt.Sprintf("%d agents use the item", len(e.Agents)) }

// usedByAgent selects, of the live agents of $1, those that use the item $2.
// A scope names an item only with a segment after its name, so a scope on every
// server or connection, such as mcp:use, names none.
var usedByAgent = map[string]string{
	v1.KindConnection: `a.connectors @> jsonb_build_array(jsonb_build_object('connection', $2::text))
		OR EXISTS (SELECT 1 FROM agent_environments ae JOIN environments e ON e.id = ae.environment_id AND e.tenant_id = a.tenant_id
			WHERE ae.agent_type_id = a.id AND e.connectors @> jsonb_build_array(jsonb_build_object('connection', $2::text)))
		OR EXISTS (SELECT 1 FROM unnest(a.grant_scopes) s
			WHERE split_part(s, ':', 1) = 'connection' AND split_part(s, ':', 2) = $2 AND split_part(s, ':', 3) <> '')`,
	v1.KindMCPServer: `EXISTS (SELECT 1 FROM unnest(a.mcp_tools || a.grant_scopes) s
		WHERE split_part(s, ':', 1) = 'mcp' AND split_part(s, ':', 2) = $2 AND split_part(s, ':', 3) <> '')`,
}

// agentsUsing returns the tenant's live agents that use the item, and locks the
// rows of all of them until the transaction ends. A kind no agent uses has none.
func (s *ConsoleStore) agentsUsing(ctx context.Context, tenantID, kind, name string) ([]AgentType, error) {
	predicate, ok := usedByAgent[kind]
	if !ok {
		return nil, nil
	}
	if _, err := s.pool.Exec(ctx, `SELECT id FROM agent_types WHERE tenant_id = $1 AND deleted_at IS NULL ORDER BY id FOR SHARE`, tenantID); err != nil {
		return nil, fmt.Errorf("lock the agents of the tenant: %w", err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.tenant_id, a.name, a.slug, a.identity_mode, a.created_by
		FROM agent_types a WHERE a.tenant_id = $1 AND a.deleted_at IS NULL AND (`+predicate+`)
		ORDER BY a.name, a.id`, tenantID, name)
	if err != nil {
		return nil, fmt.Errorf("list the agents that use %q: %w", name, err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (AgentType, error) {
		var at AgentType
		var mode string
		err := row.Scan(&at.ID, &at.TenantID, &at.Name, &at.Slug, &mode, &at.CreatedBy)
		at.IdentityMode = IdentityMode(mode)
		return at, err
	})
}

// attachments are the connections and MCP servers a save refers to by name.
type attachments struct{ connections, mcpServers []string }

// add takes the names of the connectors and of the scopes.
func (a *attachments) add(connectors []Connector, scopes ...[]string) {
	for _, c := range connectors {
		a.connections = append(a.connections, strings.TrimSpace(c.Connection))
	}
	for _, list := range scopes {
		for _, scope := range list {
			parts := strings.Split(scope, ":")
			if len(parts) < 3 {
				continue
			}
			switch parts[0] {
			case "connection":
				a.connections = append(a.connections, parts[1])
			case "mcp":
				a.mcpServers = append(a.mcpServers, parts[1])
			}
		}
	}
}

// consoleAttachments returns those of a that are console items now.
func (r *PostgresRepository) consoleAttachments(ctx context.Context, tenantID string, a attachments) ([]string, error) {
	if len(a.connections) == 0 && len(a.mcpServers) == 0 {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT kind || ' ' || name FROM console_resources WHERE tenant_id = $1
		AND ((kind = $2 AND name = ANY($3)) OR (kind = $4 AND name = ANY($5)))`,
		tenantID, v1.KindConnection, a.connections, v1.KindMCPServer, a.mcpServers)
	if err != nil {
		return nil, fmt.Errorf("read the console items of a save: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// lockAttachments shares the tenant's console lock until the transaction ends,
// and refuses with ErrAttachmentDeleted when an item of before is gone. A name
// that was no console item before is left as it is: an agent may name a
// connection or server that does not exist yet.
func (r *PostgresRepository) lockAttachments(ctx context.Context, tenantID string, a attachments, before []string) error {
	if _, err := r.pool.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtextextended($1, 0))`, consoleLockKey(tenantID)); err != nil {
		return fmt.Errorf("lock the console resources of the tenant: %w", err)
	}
	now, err := r.consoleAttachments(ctx, tenantID, a)
	if err != nil {
		return err
	}
	for _, item := range before {
		if !slices.Contains(now, item) {
			kind, name, _ := strings.Cut(item, " ")
			what := "connection"
			if kind == v1.KindMCPServer {
				what = "MCP server"
			}
			return &attachmentDeleted{what: what, name: name}
		}
	}
	return nil
}

// agentAttachments is what a save of at refers to, its environments' connectors included.
func (r *PostgresRepository) agentAttachments(ctx context.Context, at AgentType) (attachments, []string, error) {
	var a attachments
	a.add(at.Connectors, at.MCPTools, at.GrantScopes)
	envs, err := r.ListEnvironmentsByIDs(ctx, at.TenantID, environmentIDs(at.Environments))
	if err != nil {
		return a, nil, err
	}
	for _, env := range envs {
		a.add(env.Connectors)
	}
	before, err := r.consoleAttachments(ctx, at.TenantID, a)
	return a, before, err
}
