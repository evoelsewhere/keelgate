'use client';

/** @tier 3: factories-scoped. One factory with its parts and what they did, read again while the page shows. */

import { useCallback, useEffect, useState } from 'react';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { AgentType, FactoryActivity, RepositoryImport } from '@keelgate/shared/api';
import type { WriteResult } from '@keelgate/lib/write-request';
import { useHasScope } from '../../_components/permissions-provider';
import { fetchRead } from '../../agents/_services/agents-api';
import { listTriggers } from '../../triggers/_services/triggers-api';
import { toTriggerRow, type TriggerRow } from '../../triggers/_types';
import { readActivity, readImport } from '../_services/factories-api';

const FACTORY_MS = 10_000;
const ACTIVITY_MS = 20_000;

interface Read<T> {
  data: T | null;
  error: string | null;
  /** The status of the last answer that was an error, 0 for none. */
  status: number;
}

const NOTHING = { data: null, error: null, status: 0 };

/** Reads now and then again while the page can be seen. What was read stays beside the error of a later read. */
function useRepeated<T>(read: () => Promise<WriteResult<T>>, every: number) {
  const [state, setState] = useState<Read<T>>(NOTHING);
  const [reloads, setReloads] = useState(0);
  useEffect(() => {
    // Only the newest read answers. The end of the effect drops those on their way.
    let latest = 0;
    const load = async () => {
      const mine = ++latest;
      const res = await read();
      if (latest !== mine) return;
      setState((known) =>
        res.ok
          ? { data: res.data, error: null, status: 0 }
          : { data: known.data, error: res.message, status: res.status },
      );
    };
    void load();
    const whenVisible = () => {
      if (document.visibilityState === 'visible') void load();
    };
    const timer = window.setInterval(whenVisible, every);
    document.addEventListener('visibilitychange', whenVisible);
    return () => {
      latest = -1;
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', whenVisible);
    };
  }, [read, every, reloads]);
  const refresh = useCallback(() => setReloads((n) => n + 1), []);
  const replace = useCallback((data: T) => setState({ data, error: null, status: 0 }), []);
  return { ...state, refresh, replace };
}

export function useFactoryActivity(id: string, every = ACTIVITY_MS) {
  return useRepeated<FactoryActivity>(
    useCallback(() => readActivity(id), [id]),
    every,
  );
}

/**
 * The tenant's triggers, null until they are read or when the viewer may not read them. They are read again when `version`
 * changes.
 */
export function useFactoryTriggers(version?: string) {
  const allowed = useHasScope('triggers:read');
  const [triggers, setTriggers] = useState<TriggerRow[] | null>(null);
  const refresh = useCallback(() => {
    if (!allowed) return;
    void listTriggers({ window: '7d' }).then((res) => {
      if (res.error === null) setTriggers(res.triggers.map(toTriggerRow));
    });
  }, [allowed]);
  useEffect(refresh, [refresh, version]);
  return { triggers, refresh };
}

export function useFactory(id: string) {
  const factory = useRepeated<RepositoryImport>(
    useCallback(() => readImport(id), [id]),
    FACTORY_MS,
  );
  const activity = useFactoryActivity(id);
  // A sync may bring agents and triggers, and changes the time it was applied.
  const applied = factory.data?.applied_at;
  const { triggers, refresh: refreshTriggers } = useFactoryTriggers(applied);

  const [agents, setAgents] = useState<AgentType[] | null>(null);
  useEffect(() => {
    let open = true;
    void fetchRead<{ data: AgentType[] }>(ApiRoute.agentTypes.list()).then(({ data }) => {
      if (open && data) setAgents(data.data);
    });
    return () => {
      open = false;
    };
  }, [applied]);

  return { factory, activity, agents, triggers, refreshTriggers };
}
