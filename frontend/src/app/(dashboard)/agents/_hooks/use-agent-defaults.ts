'use client';

/** @tier 3 — agents-scoped. The organization's defaults for agents, read and saved through the BFF. */

import { useCallback, useEffect, useState } from 'react';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { AgentDefaults } from '@keelgate/shared/api';
import { getData } from '../../catalogs/_services/skills-api';
import type { SkillsLoadError } from '../../catalogs/_types';

export function useAgentDefaults(wanted = true) {
  const [defaults, setDefaults] = useState<AgentDefaults | null>(null);
  const [error, setError] = useState<SkillsLoadError | null>(null);

  const load = useCallback(
    () =>
      getData<AgentDefaults>(ApiRoute.agentDefaults.PATH()).then((res) => {
        setError(res.error);
        if (!res.error) setDefaults(res.data);
      }),
    [],
  );
  useEffect(() => {
    if (wanted) void load();
  }, [wanted, load]);

  /** Saves the fields given. True once saved. */
  const save = useCallback(async (change: Partial<AgentDefaults>) => {
    const res = await getData<AgentDefaults>(ApiRoute.agentDefaults.PATH(), undefined, {
      method: 'PUT',
      body: change,
    });
    setError(res.error);
    if (!res.error) setDefaults(res.data);
    return !res.error;
  }, []);

  return { defaults, error, reload: () => void load(), save };
}
