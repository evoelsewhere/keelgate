// ── Display-layer types for the Connections feature ───────────────────────────
//
// Connections come from files, from integrations and from the console, all
// listed by keelgate-agents. The page computes, from the agent-type list, which
// agents attach each connection.

import type { ConnectionCatalogEntry, AgentType } from '@keelgate/shared/api';
import type { ConnectionItem } from '@keelgate/shared/console-items';

/** An agent that attaches a connection. */
export interface ConnectionUsage {
  slug: string;
  name: string;
}

export interface ConnectionRow {
  name: string;
  adapter: string;
  /** The connection's grantable action vocabulary (its adapter's declared actions). */
  actions: string[];
  /** Agents that attach this connection via one of their connectors. */
  usedBy: ConnectionUsage[];
  /** The Integration that owns the connection. */
  integration?: string;
  /** Who owns it and how it is set up. Absent where only the catalog was read. */
  item?: ConnectionItem;
}

// ── Builder ───────────────────────────────────────────────────────────────────

/**
 * Builds the display rows for the Connections page.
 *
 * For each connection in the catalog, `usedBy` is computed by scanning every
 * agent type's `connectors`: an agent uses a connection when one of its
 * connectors' `connection` matches the connection name.
 */
export function buildConnectionRows(
  catalog: (ConnectionCatalogEntry | ConnectionItem)[],
  agentTypes: AgentType[],
): ConnectionRow[] {
  return catalog.map((conn) => {
    const usedBy: ConnectionUsage[] = [];
    for (const agent of agentTypes) {
      const connector = (agent.connectors ?? []).find((c) => c.connection === conn.name);
      if (connector) {
        usedBy.push({ slug: agent.slug, name: agent.name });
      }
    }
    return {
      name: conn.name,
      adapter: conn.adapter,
      actions: conn.actions,
      usedBy,
      ...(conn.integration && { integration: conn.integration }),
      ...('managed_by' in conn && { item: conn }),
    };
  });
}

// ── Display helpers ───────────────────────────────────────────────────────────

export { adapterLabel } from '@keelgate/components/adapter-label';
