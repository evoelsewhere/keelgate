'use client';

import { useCallback, useEffect, useState } from 'react';
import type { AgentTypeRow } from '@keelgate/app/(dashboard)/agents/_types';
import { fetchAgentTypes } from '@keelgate/app/(dashboard)/agents/_services/agents-api';

/** The active agents the viewer can see, read on mount and again on `retry`. Null while loading. */
export function useActiveAgents(): {
  agents: { list: AgentTypeRow[]; error: string | null } | null;
  retry: () => void;
} {
  const [agents, setAgents] = useState<{ list: AgentTypeRow[]; error: string | null } | null>(null);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let live = true;
    // A response the page cannot read shows as an error, not a blank page.
    void fetchAgentTypes()
      .catch(() => ({ data: [], error: 'The agents could not be read.' }))
      .then(({ data, error }) => {
        if (live) setAgents({ list: data.filter((a) => a.state === 'active'), error });
      });
    return () => {
      live = false;
    };
  }, [attempt]);
  const retry = useCallback(() => {
    setAgents(null);
    setAttempt((n) => n + 1);
  }, []);
  return { agents, retry };
}
