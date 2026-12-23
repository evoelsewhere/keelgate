'use client';

/** @tier 3 — catalogs-scoped. One list read on mount, kept by the page so that its tab can count it. */

import { useCallback, useEffect, useState } from 'react';
import type { FetchResult } from '../_services/skills-api';
import type { SkillsLoadError } from '../_types';

export interface Loaded<T> {
  /** Null until the first answer. */
  data: T | null;
  error: SkillsLoadError | null;
  reload: () => void;
}

/** `read` must be stable: a module's function, not one made in a render. */
export function useLoaded<T>(read: () => Promise<FetchResult<T>>): Loaded<T> {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<SkillsLoadError | null>(null);

  const load = useCallback(
    () =>
      read().then((res) => {
        setError(res.error);
        if (!res.error) setData(res.data);
      }),
    [read],
  );
  useEffect(() => {
    void load();
  }, [load]);

  return { data, error, reload: useCallback(() => void load(), [load]) };
}
