'use client';

// ── useAgents ─────────────────────────────────────────────────────────────────
//
// Owns all reactive state for the /agents list page. Accepts initial server-
// rendered data so the page renders immediately without a loading flash.
//
// FeatureStateShape upgrade contract: when this feature graduates to Zustand,
// the store's state + actions must satisfy the AgentsStateShape interface.

import { useState, useCallback, useEffect } from 'react';
import type { AgentRunStats } from '@keelgate/shared/api';
import { fetchAgentTypes, fetchRunStats } from '../_services/agents-api';
import { onAgentCreated } from '../_lib/agent-created';
import { DEFAULT_PERIOD } from '../_lib/spend';
import { toAgentListRow } from '../_types';
import type { AgentListRow } from '../_types';

export type LoadStatus = 'idle' | 'loading' | 'success' | 'error';

export interface AgentsStateShape {
  agentTypes: AgentListRow[];
  /** Tenant run stats for the default window; null when they could not be read. */
  runStats: AgentRunStats | null;
  status: LoadStatus;
  error: string | null;
  refresh: () => Promise<void>;
}

export function useAgents(
  initialAgentTypes: AgentListRow[],
  initialRunStats: AgentRunStats | null,
  initialError: string | null,
): AgentsStateShape {
  const [agentTypes, setAgentTypes] = useState<AgentListRow[]>(initialAgentTypes);
  const [runStats, setRunStats] = useState<AgentRunStats | null>(initialRunStats);
  const [status, setStatus] = useState<LoadStatus>(
    initialError ? 'error' : initialAgentTypes.length > 0 ? 'success' : 'idle',
  );
  const [error, setError] = useState<string | null>(initialError);

  const refresh = useCallback(async () => {
    setStatus('loading');
    setError(null);

    const typesResult = await fetchAgentTypes();
    if (typesResult.error) {
      setError(typesResult.error);
      setStatus('error');
      return;
    }

    setAgentTypes(typesResult.data.map(toAgentListRow));

    const statsResult = await fetchRunStats(DEFAULT_PERIOD);
    if (statsResult.data) setRunStats(statsResult.data);

    setStatus('success');
  }, []);

  useEffect(() => onAgentCreated(() => void refresh()), [refresh]);

  return { agentTypes, runStats, status, error, refresh };
}
