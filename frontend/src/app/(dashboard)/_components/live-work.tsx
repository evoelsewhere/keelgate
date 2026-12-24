'use client';

/**
 * @tier 3 — dashboard-shell-scoped. What the agents are doing now, for the sidebar and the top bar:
 * the runs at work, and how many run, wait for a person or failed lately. It reads what the Runs
 * page reads; nothing here has an endpoint of its own.
 */

import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { AgentRunStats, RunsPageResponse, RunWithAttribution } from '@keelgate/shared/api';
import { useSession } from './permissions-provider';

/** How often it is read again while the page is in view. */
const REFRESH_MS = 30_000;
/** The window in which a failed run still counts as needing a person. */
const FAILED_WINDOW = '24h';
const OPEN_STATES = 'idle,pending,starting,active,completing';
/** Enough for the sidebar's rows; the figures count every run. */
const OPEN_LIMIT = '20';

const OPEN_RUNS_URL = `${ApiRoute.runs.list()}?${new URLSearchParams({
  state: OPEN_STATES,
  limit: OPEN_LIMIT,
}).toString()}`;

export interface LiveWork {
  /** Null until it is known, and after reads that never succeeded. */
  counts: { running: number; waiting: number; failed: number } | null;
  /** Runs at work or waiting for a person, newest first. Null until known. */
  runs: RunWithAttribution[] | null;
}

const NOTHING_KNOWN: LiveWork = { counts: null, runs: null };

const LiveWorkContext = createContext<LiveWork>(NOTHING_KNOWN);

export const isWaiting = (run: Pick<RunWithAttribution, 'state'>) => run.state === 'idle';

export function countsOf(stats: AgentRunStats): NonNullable<LiveWork['counts']> {
  return {
    running: stats.current.live,
    waiting: stats.current.by_state.idle ?? 0,
    failed: stats.failed,
  };
}

/** What the address answers with, or null when it could not be read. */
async function read<T>(url: string): Promise<T | null> {
  try {
    const res = await fetch(url);
    return res.ok ? ((await res.json()) as T) : null;
  } catch {
    return null;
  }
}

/**
 * Reads once the session is known, again every half minute while the tab is visible, and when the
 * person comes back to it. A failed read keeps what was known before, so no wrong figure shows.
 */
export function LiveWorkProvider({ children }: { children: ReactNode }) {
  // Runs need no scope: the endpoints answer with those the viewer may read.
  const { loaded } = useSession();
  const [work, setWork] = useState<LiveWork>(NOTHING_KNOWN);

  useEffect(() => {
    if (!loaded) return;
    let gone = false;
    let last = 0;

    async function refresh() {
      if (document.visibilityState !== 'visible' || Date.now() - last < REFRESH_MS) return;
      last = Date.now();
      const [stats, open] = await Promise.all([
        read<{ data: AgentRunStats | null }>(ApiRoute.runs.stats(FAILED_WINDOW)),
        read<RunsPageResponse>(OPEN_RUNS_URL),
      ]);
      if (gone) return;
      setWork((known) => ({
        counts: stats?.data ? countsOf(stats.data) : known.counts,
        runs: open?.data ?? known.runs,
      }));
    }
    const tick = () => void refresh();
    tick();
    const timer = setInterval(tick, REFRESH_MS);
    document.addEventListener('visibilitychange', tick);

    return () => {
      gone = true;
      clearInterval(timer);
      document.removeEventListener('visibilitychange', tick);
    };
  }, [loaded]);

  return <LiveWorkContext.Provider value={work}>{children}</LiveWorkContext.Provider>;
}

/** Supplies fixed work. For tests and stories, where there is no endpoint to read. */
export function StaticLiveWorkProvider({
  work,
  children,
}: {
  work: Partial<LiveWork>;
  children: ReactNode;
}) {
  return (
    <LiveWorkContext.Provider value={{ ...NOTHING_KNOWN, ...work }}>
      {children}
    </LiveWorkContext.Provider>
  );
}

export function useLiveWork(): LiveWork {
  return useContext(LiveWorkContext);
}
