'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import type { Factory } from '@keelgate/shared/api';
import { listFactories } from '../_services/factories-api';

/** How often a factory that is not finished is read again. */
const POLL_MS = 10_000;

/** The tenant's factories, null until they are read. */
export function useFactories() {
  const [factories, setFactories] = useState<Factory[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  const refresh = useCallback(() => {
    void listFactories().then((res) => {
      if (res.ok) setFactories(res.data.factories);
      setError(res.ok ? null : res.message);
    });
  }, []);

  useEffect(refresh, [refresh]);

  const unfinished = factories?.some((f) => f.import && !f.import.settled) ?? false;
  useEffect(() => {
    if (!unfinished) return;
    const timer = setInterval(refresh, POLL_MS);
    return () => clearInterval(timer);
  }, [unfinished, refresh]);

  return { factories, error, refresh };
}

export interface FactoryRef {
  id: string;
  name: string;
}

/**
 * The factory each agent is in, by the agent's id, without those in General. It is read only when `needed` and again when
 * `version` changes, and stays empty when it cannot be read: the pages that use it are about something else.
 */
export function useFactoryOfAgents(needed: boolean, version = 0): ReadonlyMap<string, FactoryRef> {
  const [factories, setFactories] = useState<Factory[]>([]);
  useEffect(() => {
    if (!needed) return;
    let open = true;
    void listFactories().then((res) => {
      if (open && res.ok) setFactories(res.data.factories);
    });
    return () => {
      open = false;
    };
  }, [needed, version]);
  return useMemo(
    () =>
      new Map(
        factories
          .filter((f) => !f.general)
          .flatMap(({ id, name, agents }) =>
            agents.map((agent): [string, FactoryRef] => [agent.id, { id, name }]),
          ),
      ),
    [factories],
  );
}
