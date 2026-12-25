import 'server-only';

import type { AgentRunStats, AgentType } from '@keelgate/shared/api';
import { agentsClient, fetchTenantRunStats } from '@keelgate/server/agents-client';
import { loadFailure } from '@keelgate/server/load-failure';
import type { Loaded } from '@keelgate/server/load-failure';
import { DEFAULT_PERIOD } from '../_lib/spend';
import { toAgentTypeRow } from '../_types';
import type { AgentTypeRow } from '../_types';

export interface AgentsResult {
  agentTypes: Loaded<AgentTypeRow[]>;
  runStats: AgentRunStats | null;
}

/**
 * The agent types and the tenant's run stats for the default window. Each loads on its own, so a
 * caller who may read agents but not runs still sees the agents. The stats are best-effort: null
 * when they cannot be read.
 */
export async function fetchAgentsFromBFF(
  accessToken: string,
  tenantId: string,
  timeZone?: string,
): Promise<AgentsResult> {
  const [types, stats] = await Promise.allSettled([
    agentsClient(accessToken).get<{ agent_types: AgentType[] }>(
      `/api/v1/agent-types?tenant_id=${encodeURIComponent(tenantId)}`,
    ),
    fetchTenantRunStats(accessToken, DEFAULT_PERIOD, timeZone),
  ]);

  const agentTypes =
    types.status === 'fulfilled' ? (types.value?.agent_types ?? []).map(toAgentTypeRow) : [];
  return {
    agentTypes:
      types.status === 'fulfilled'
        ? { ok: true, data: agentTypes }
        : loadFailure(types.reason, 'agents'),
    runStats: stats.status === 'fulfilled' ? (stats.value ?? null) : null,
  };
}
