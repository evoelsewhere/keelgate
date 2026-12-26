'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import type { RepositoryImport } from '@keelgate/shared/api';
import { listImports } from '../_services/factories-api';

/** How often a factory that is not finished is read again. */
const POLL_MS = 10_000;

/** The tenant's factories, null until they are read. */
export function useFactories() {
  const [factories, setFactories] = useState<RepositoryImport[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  const refresh = useCallback(() => {
    void listImports().then((res) => {
      if (res.ok) setFactories(res.data.imports);
      setError(res.ok ? null : res.message);
    });
  }, []);

  useEffect(refresh, [refresh]);

  const unfinished = factories?.some((i) => !i.settled) ?? false;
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
 * The factory each agent came from, by the agent's id. It is read only when `needed`, and stays empty
 * when it cannot be read: the pages that use it are about something else.
 */
export function useFactoryOfAgents(needed: boolean): ReadonlyMap<string, FactoryRef> {
  const [factories, setFactories] = useState<RepositoryImport[]>([]);
  useEffect(() => {
    if (!needed) return;
    let open = true;
    void listImports().then((res) => {
      if (open && res.ok) setFactories(res.data.imports);
    });
    return () => {
      open = false;
    };
  }, [needed]);
  return useMemo(
    () =>
      new Map(
        factories.flatMap(({ id, name, items }) =>
          items.flatMap((item): [string, FactoryRef][] =>
            item.kind === 'agents' && item.id ? [[item.id, { id, name }]] : [],
          ),
        ),
      ),
    [factories],
  );
}
