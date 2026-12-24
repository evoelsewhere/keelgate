'use client';

import { useCallback, useEffect, useState } from 'react';
import type { RepositoryImport } from '@keelgate/shared/api';
import { listImports } from '../_services/repository-imports-api';

/** How often an import that is not finished is read again. */
const POLL_MS = 10_000;

/** The tenant's imports. None are shown when they cannot be read: the agents are what the page is for. */
export function useRepositoryImports() {
  const [imports, setImports] = useState<RepositoryImport[]>([]);

  const refresh = useCallback(() => {
    void listImports().then((res) => {
      if (res.ok) setImports(res.data.imports);
    });
  }, []);

  useEffect(refresh, [refresh]);

  const unfinished = imports.some((i) => !i.settled);
  useEffect(() => {
    if (!unfinished) return;
    const timer = setInterval(refresh, POLL_MS);
    return () => clearInterval(timer);
  }, [unfinished, refresh]);

  /** Shows the answer of a change without another read. */
  const replace = useCallback(
    (next: RepositoryImport) =>
      setImports((now) =>
        now.some((i) => i.id === next.id)
          ? now.map((i) => (i.id === next.id ? next : i))
          : [...now, next],
      ),
    [],
  );

  return { imports, refresh, replace };
}
