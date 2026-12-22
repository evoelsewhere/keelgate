'use client';

/**
 * @tier 3 — dashboard-scoped. The live figures the sidebar shows beside entries and groups:
 * runs running, runs that failed lately, and agents with a run in flight. They come from the run
 * stats the Runs page already reads (`/api/agents/runs/stats`); nothing here is its own endpoint.
 */

import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { AgentRunStats } from '@keelgate/shared/api';
import type { NavBadgeKey } from '../_utils/nav-entries';
import { useSession } from './permissions-provider';

/** How often the figures are read again while the page is in view. */
const REFRESH_MS = 30_000;
/** The window a failed run still counts as needing attention. */
const ATTENTION_WINDOW = '24h';

export interface NavBadge {
  count: number;
  /** The status the count carries: running work is `pending`, work that failed is `error`. */
  tone: 'pending' | 'error';
  /** What the count means, read by screen readers and shown in the tooltip. */
  label: string;
}

export type NavBadges = Partial<Record<NavBadgeKey, NavBadge>>;

const NavBadgesContext = createContext<NavBadges>({});

/** Turns the run stats into the figures the sidebar shows. A zero shows no badge. */
export function badgesFromRunStats(stats: AgentRunStats): NavBadges {
  const badges: NavBadges = {};
  const running = stats.current.live;
  if (running > 0) {
    badges['runs-running'] = {
      count: running,
      tone: 'pending',
      label: running === 1 ? '1 run running' : `${running} runs running`,
    };
  }
  const agents = Object.values(stats.current.live_by_agent_type).filter((n) => n > 0).length;
  if (agents > 0) {
    badges['agents-running'] = {
      count: agents,
      tone: 'pending',
      label: agents === 1 ? '1 agent running' : `${agents} agents running`,
    };
  }
  if (stats.failed > 0) {
    badges['runs-attention'] = {
      count: stats.failed,
      tone: 'error',
      label:
        stats.failed === 1
          ? '1 run failed in the last 24 hours'
          : `${stats.failed} runs failed in the last 24 hours`,
    };
  }
  return badges;
}

/**
 * Reads the run stats once the session is known and again every half minute while the tab is
 * visible. A failed read leaves the figures empty: the sidebar
 * shows no badge rather than a wrong one.
 */
export function NavBadgesProvider({ children }: { children: ReactNode }) {
  // The Runs page needs no scope: the endpoint counts the runs the viewer may read.
  const { loaded } = useSession();
  const [badges, setBadges] = useState<NavBadges>({});

  useEffect(() => {
    if (!loaded) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;

    async function read() {
      if (document.visibilityState === 'visible') {
        try {
          const res = await fetch(ApiRoute.runs.stats(ATTENTION_WINDOW));
          if (res.ok) {
            const body = (await res.json()) as { data: AgentRunStats | null };
            if (!cancelled) setBadges(body.data ? badgesFromRunStats(body.data) : {});
          }
        } catch {
          // Best effort: the badges keep what they last showed.
        }
      }
      if (!cancelled) timer = setTimeout(() => void read(), REFRESH_MS);
    }
    void read();

    return () => {
      cancelled = true;
      if (timer) clearTimeout(timer);
    };
  }, [loaded]);

  const value = useMemo(() => badges, [badges]);
  return <NavBadgesContext.Provider value={value}>{children}</NavBadgesContext.Provider>;
}

/** Supplies fixed figures. For tests and stories, where there is no run stats endpoint. */
export function StaticNavBadgesProvider({
  badges,
  children,
}: {
  badges: NavBadges;
  children: ReactNode;
}) {
  return <NavBadgesContext.Provider value={badges}>{children}</NavBadgesContext.Provider>;
}

export function useNavBadges(): NavBadges {
  return useContext(NavBadgesContext);
}
