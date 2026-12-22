'use client';

/** @tier 3 — agents-scoped. Client boundary that owns the AgentsProvider. */

import { AgentsProvider } from '../_context/agents-context';
import { AgentsPage } from './agents-page';
import type { AgentInsightsResponse, AgentRunStats } from '@keelgate/shared/api';
import type { AgentListRow } from '../_types';

interface AgentsShellProps {
  initialAgentTypes: AgentListRow[];
  initialRunStats: AgentRunStats | null;
  initialError: string | null;
  /** The 7-day insights the server render fetched. */
  initialInsights?: AgentInsightsResponse | null;
}

export function AgentsShell({
  initialAgentTypes,
  initialRunStats,
  initialError,
  initialInsights,
}: AgentsShellProps) {
  return (
    <AgentsProvider
      initialAgentTypes={initialAgentTypes}
      initialRunStats={initialRunStats}
      initialError={initialError}
    >
      <AgentsPage {...(initialInsights ? { initialInsights } : {})} />
    </AgentsProvider>
  );
}
