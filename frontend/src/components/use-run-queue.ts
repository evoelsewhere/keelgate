'use client';

/**
 * @tier 2 — keelgate-domain-aware shared hook: what queued runs wait for, by run id. Used by: the Runs
 * page and the page of a run.
 *
 * It is read every five seconds while the tab is visible and one of `runIds` is queued. A run that is
 * no longer queued is not in the answer. A read that fails empties it, since what a run waited for a
 * while ago says nothing about now.
 */
import { useCallback, useEffect, useState } from 'react';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { QueuedRun } from '@keelgate/shared/api';

const REFRESH_MS = 5_000;
/** A page shows fewer; more would make the address too long. */
const MAX_IDS = 100;

export type RunQueue = ReadonlyMap<string, QueuedRun>;
const NONE: RunQueue = new Map();

async function fetchQueue(ids: string[]): Promise<RunQueue> {
  try {
    const res = await fetch(ApiRoute.runs.queue(ids.slice(0, MAX_IDS)), {
      cache: 'no-store',
    });
    if (!res.ok) return NONE;
    const { data } = (await res.json()) as { data: QueuedRun[] };
    return new Map(data.map((q) => [q.run_id, q]));
  } catch {
    return NONE;
  }
}

/** `runIds` are the queued runs on the page. `reload` reads the queue at once, after a change to it. */
export function useRunQueue(runIds: readonly string[]): { queue: RunQueue; reload: () => void } {
  const key = [...runIds].sort().join(',');
  const [queue, setQueue] = useState<RunQueue>(NONE);
  const [reloads, setReloads] = useState(0);

  useEffect(() => {
    if (key === '') return;
    // Only the newest read answers. The end of the effect drops those on their way.
    let latest = 0;
    const read = async () => {
      const mine = ++latest;
      const next = await fetchQueue(key.split(','));
      if (latest === mine) setQueue(next);
    };
    void read();
    const whenVisible = () => {
      if (document.visibilityState === 'visible') void read();
    };
    const timer = window.setInterval(whenVisible, REFRESH_MS);
    document.addEventListener('visibilitychange', whenVisible);
    return () => {
      latest = -1;
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', whenVisible);
    };
  }, [key, reloads]);

  const reload = useCallback(() => setReloads((n) => n + 1), []);
  return { queue: key === '' ? NONE : queue, reload };
}
