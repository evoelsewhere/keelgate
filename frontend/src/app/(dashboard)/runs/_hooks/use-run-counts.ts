'use client';

/**
 * @tier 3 — runs-scoped. The run stats behind the counts of the state filter: read once the session is
 * known, again every half minute while the tab is visible, and shortly after the live feed shows a
 * new run or a changed state.
 */

import { useCallback, useEffect, useRef, useState } from 'react';
import type { AgentRunStats, RunWithAttribution } from '@keelgate/shared/api';
import { useSession } from '../../_components/permissions-provider';
import { fetchRunCounts } from '../_services/runs-api';

const REFRESH_MS = 30_000;
/** How long after a change the counts are read, so a burst of changes costs one read. */
const CHANGE_DELAY_MS = 2_000;

export interface RunCounts {
  status: 'loading' | 'ready' | 'unavailable';
  stats: AgentRunStats | null;
}

/** The parts of the live feed that say a run was created or changed state. */
export interface RunChanges {
  runs: RunWithAttribution[];
  liveIds: ReadonlySet<string>;
  freshCount: number;
}

export function useRunCounts({ runs, liveIds, freshCount }: RunChanges): RunCounts {
  const { loaded } = useSession();
  const [counts, setCounts] = useState<RunCounts>({ status: 'loading', stats: null });
  // Only the newest read answers.
  const latest = useRef(0);

  const read = useCallback(() => {
    const mine = ++latest.current;
    void fetchRunCounts().then((stats) => {
      if (latest.current !== mine) return;
      // A failed refresh keeps the counts last read.
      setCounts((previous) => {
        if (stats) return { status: 'ready', stats };
        return previous.stats ? previous : { status: 'unavailable', stats: null };
      });
    });
  }, []);

  useEffect(() => {
    if (!loaded) return;
    read();
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') read();
    }, REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [loaded, read]);

  // The state of every run seen so far. Another page of runs is not a change.
  const states = useRef(new Map<string, string>());
  const created = useRef({ live: liveIds.size, fresh: freshCount });
  const pending = useRef<number | undefined>(undefined);
  useEffect(() => {
    let changed = liveIds.size > created.current.live || freshCount > created.current.fresh;
    created.current = { live: liveIds.size, fresh: freshCount };
    for (const run of runs) {
      const seen = states.current.get(run.id);
      if (seen !== undefined && seen !== run.state) changed = true;
      states.current.set(run.id, run.state);
    }
    // A read already on its way to starting covers this change too, so changes that keep coming
    // do not put it off.
    if (!changed || pending.current !== undefined) return;
    pending.current = window.setTimeout(() => {
      pending.current = undefined;
      read();
    }, CHANGE_DELAY_MS);
  }, [runs, liveIds, freshCount, read]);

  useEffect(() => () => window.clearTimeout(pending.current), []);

  return counts;
}
