import 'server-only';

import { agentsClient } from '@keelgate/server/agents-client';
import type { AgentType } from '@keelgate/shared/api';

/** The tenant's agents by slug and name. Empty when they cannot be read: names are an extra. */
export async function listAgentNames(
  accessToken: string,
  tenantId: string,
): Promise<{ slug: string; name: string }[]> {
  try {
    const res = await agentsClient(accessToken).get<{ agent_types: AgentType[] }>(
      `/api/v1/agent-types?tenant_id=${encodeURIComponent(tenantId)}`,
    );
    return (res?.agent_types ?? []).map(({ slug, name }) => ({ slug, name }));
  } catch {
    return [];
  }
}
