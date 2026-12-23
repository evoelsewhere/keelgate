/** The names of the triggers and agents that use an integration, for the disconnect dialog. */

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { AgentType, Integration, TriggerList } from '@keelgate/shared/api';

/** A list is null when it could not be read. The dialog then shows the count only. */
export interface IntegrationUsage {
  triggers: string[] | null;
  agents: string[] | null;
}

async function read<T>(url: string, signal: AbortSignal): Promise<T | null> {
  try {
    const res = await fetch(url, { cache: 'no-store', signal });
    if (!res.ok) return null;
    return ((await res.json()) as { data?: T }).data ?? null;
  } catch {
    return null;
  }
}

/** Mirrors how keelgate-agents counts the two. */
export async function fetchIntegrationUsage(
  integration: Integration,
  signal: AbortSignal,
): Promise<IntegrationUsage> {
  const { webhook_path, connection, mcp_server } = integration;
  // A console integration's webhook source has the id that ends its webhook address.
  const sourceId = webhook_path.split('/').pop();
  const [triggers, agents] = await Promise.all([
    read<TriggerList>(ApiRoute.triggers.list(), signal),
    read<AgentType[]>(ApiRoute.agentTypes.list(), signal),
  ]);
  const usesIt = (agent: AgentType) =>
    (connection !== '' && agent.connectors?.some((c) => c.connection === connection)) ||
    (mcp_server !== '' &&
      agent.mcp_tools?.some((t) => t.startsWith(`mcp:${mcp_server}:`) && t.endsWith(':use')));
  return {
    triggers: triggers?.triggers.filter((t) => t.source_id === sourceId).map((t) => t.name) ?? null,
    agents: agents?.filter(usesIt).map((a) => a.name) ?? null,
  };
}
