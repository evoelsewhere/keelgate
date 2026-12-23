'use client';

import { useEffect, useState } from 'react';
import type { FetchResult } from '../_services/integrations-api';
import type { LoadError } from '../_types';

/** A BFF read: loading until it answers, then its data or its error. */
export type Load<T> =
  { status: 'loading' } | { status: 'ready'; data: T } | { status: 'error'; error: LoadError };

/**
 * Reads `name` with `fetcher` on mount and again when either changes, or `attempt` does: a
 * "Try again" counts it up. Pass a stable `fetcher`.
 */
export function useLoad<T>(
  name: string,
  fetcher: (name: string, signal: AbortSignal) => Promise<FetchResult<T>>,
  attempt = 0,
): Load<T> {
  const [load, setLoad] = useState<{ key: string; result: FetchResult<T> } | null>(null);
  const key = `${attempt}:${name}`;

  useEffect(() => {
    const controller = new AbortController();
    void fetcher(name, controller.signal).then((result) => {
      if (!controller.signal.aborted) setLoad({ key, result });
    });
    return () => controller.abort();
  }, [name, fetcher, key]);

  if (load === null || load.key !== key) return { status: 'loading' };
  return load.result.error === null
    ? { status: 'ready', data: load.result.data }
    : { status: 'error', error: load.result.error };
}
