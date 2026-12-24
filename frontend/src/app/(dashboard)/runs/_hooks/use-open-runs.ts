'use client';

/**
 * @tier 3 — runs-scoped. The runs in progress under the person, agent, source and search filters:
 * read on their own, again whenever the counts are, and kept current by the feed between reads.
 */

import { useEffect, useMemo, useRef, useState } from 'react';
import type { RunWithAttribution } from '@keelgate/shared/api';
import { OPEN_STATES, openRuns } from '../_lib/open-runs';
import { fetchRunsPage } from '../_services/runs-api';
import { runFilterParams, type RunFilters } from '../_types';

/** More than this are open at once only on a very busy platform; the state filters list them all. */
export const OPEN_RUNS_LIMIT = 50;

const NONE: RunWithAttribution[] = [];

/** `counted` is the last read of the counts: a new one means that runs may have changed state. */
export function useOpenRuns(
  filters: RunFilters,
  feed: readonly RunWithAttribution[],
  counted: unknown,
  enabled: boolean,
): RunWithAttribution[] {
  const key = runFilterParams({ ...filters, quick: 'all' }).toString();
  const [read, setRead] = useState<{ key: string; runs: RunWithAttribution[] }>({
    key,
    runs: NONE,
  });
  const latest = useRef(0);

  useEffect(() => {
    if (!enabled) return;
    const mine = ++latest.current;
    const query = new URLSearchParams(key);
    query.set('state', OPEN_STATES.join(','));
    query.set('limit', String(OPEN_RUNS_LIMIT));
    void fetchRunsPage(query).then(({ page }) => {
      // A failed read keeps what is shown; the feed's own error says that runs do not load.
      if (page && latest.current === mine) setRead({ key, runs: page.runs });
    });
  }, [key, counted, enabled]);

  const runs = read.key === key ? read.runs : NONE;
  return useMemo(() => (enabled ? openRuns(runs, feed) : NONE), [enabled, runs, feed]);
}
