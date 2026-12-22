'use client';

/**
 * @tier 3 — my-usage-scoped. How many runs the person started in the period, counted with the same
 * filter the Runs page uses for "Mine", so the figure and its link agree.
 */
import { useEffect, useState } from 'react';
import { ApiRoute } from '@keelgate/lib/routing';
import type { AnalyticsDays } from '../../_types';

/** The most runs one read counts; more reads as this many and over. */
const LIMIT = 200;

type Count =
  { days: AnalyticsDays; runs: number; more: boolean } | { days: AnalyticsDays; failed: true };

/** The figure to show: "…" while counting, "Unavailable" when the runs could not be read. */
export function useStartedRuns(days: AnalyticsDays): string {
  const [count, setCount] = useState<Count | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    const after = new Date(Date.now() - days * 86_400_000).toISOString();
    const query = new URLSearchParams({
      mine: 'true',
      created_after: after,
      limit: String(LIMIT),
    });
    void fetch(`${ApiRoute.runs.list()}?${query.toString()}`, {
      cache: 'no-store',
      signal: controller.signal,
    })
      .then(async (res) => {
        if (!res.ok) throw new Error(res.statusText);
        const body = (await res.json()) as { data?: unknown[]; next_cursor?: string | null };
        setCount({ days, runs: body.data?.length ?? 0, more: Boolean(body.next_cursor) });
      })
      .catch(() => {
        if (!controller.signal.aborted) setCount({ days, failed: true });
      });
    return () => controller.abort();
  }, [days]);

  const current = count?.days === days ? count : null;
  if (current === null) return '…';
  if ('failed' in current) return 'Unavailable';
  return `${current.runs.toLocaleString('en-US')}${current.more ? '+' : ''}`;
}
