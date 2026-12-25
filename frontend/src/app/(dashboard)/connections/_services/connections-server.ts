import 'server-only';

import type { AgentType } from '@keelgate/shared/api';
import { agentsClient } from '@keelgate/server/agents-client';
import { ApiError } from '@keelgate/server/client';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { listConnectionItems } from '@keelgate/server/console-items';
import { buildConnectionRows } from '../_types';
import type { ConnectionRow } from '../_types';

export type ConnectionsResult =
  | {
      ok: true;
      rows: ConnectionRow[];
      /** Why "used by" is empty for every row, when the agents could not be read. */
      usedByError: string | null;
      /** False when the tenant takes its changes from files. */
      apiAuthoring: boolean;
    }
  | { ok: false; message: string };

/**
 * Loads the tenant's connections and computes, for each connection,
 * which agents attach it and through which actions.
 *
 * Two upstreams:
 *   - keelgate-agents' connections (via `listConnectionItems`), and
 *   - the keelgate-agents agent-type list (via `agentsClient`, the same client
 *     the /agents page uses) to derive `usedBy`.
 *
 * A catalog that cannot be read is `ok: false` with the reason: an empty list
 * would say that the tenant has no connections. The agent-type list is
 * best-effort: if it fails, rows are still returned with empty `usedBy`.
 */
export async function fetchConnections(
  accessToken: string,
  tenantId: string,
): Promise<ConnectionsResult> {
  try {
    const catalog = await listConnectionItems(accessToken);
    const agentTypes = await loadAgentTypes(accessToken, tenantId);
    return {
      ok: true,
      rows: buildConnectionRows(catalog.items, agentTypes.ok ? agentTypes.data : []),
      apiAuthoring: catalog.apiAuthoring,
      usedByError: agentTypes.ok ? null : agentTypes.message,
    };
  } catch (err) {
    if (err instanceof ApiError) {
      return { ok: false, message: loadErrorMessage(err.status, 'connections') };
    }
    return { ok: false, message: 'Failed to load connections' };
  }
}

// usedBy is derived data. If the agent-type list is unavailable the catalog
// still renders, with the reason usage is missing.
async function loadAgentTypes(
  accessToken: string,
  tenantId: string,
): Promise<{ ok: true; data: AgentType[] } | { ok: false; message: string }> {
  try {
    const client = agentsClient(accessToken);
    const upstream = await client.get<{ agent_types: AgentType[] }>(
      `/api/v1/agent-types?tenant_id=${encodeURIComponent(tenantId)}`,
    );
    return { ok: true, data: upstream?.agent_types ?? [] };
  } catch (err) {
    if (err instanceof ApiError) {
      return { ok: false, message: loadErrorMessage(err.status, 'agents') };
    }
    throw err;
  }
}
