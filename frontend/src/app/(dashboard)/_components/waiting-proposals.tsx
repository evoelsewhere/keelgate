'use client';

/**
 * @tier 3 · dashboard-shell-scoped. The memory proposals that wait for a person, read once for the
 * top bar, the dashboard, the Memory page and the agent's Memory tab, so that they show one figure.
 */

import { createContext, useContext, useEffect, type ReactNode } from 'react';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { WaitingMemoriesResponse } from '@keelgate/shared/api';
import { useRead, type Read } from '../agents/_hooks/use-read';
import { useSession } from './permissions-provider';

/** How often it is read again while the page is in view. */
const REFRESH_MS = 30_000;

type WaitingProposals = Read<WaitingMemoriesResponse>;

const NOTHING_KNOWN: WaitingProposals = {
  data: null,
  error: null,
  loading: false,
  reload: () => Promise.resolve(null),
  retry: () => undefined,
};

const WaitingProposalsContext = createContext<WaitingProposals>(NOTHING_KNOWN);

export function WaitingProposalsProvider({ children }: { children: ReactNode }) {
  // It needs no scope: the endpoint answers with what the viewer may read.
  const { loaded } = useSession();
  const waiting = useRead<WaitingMemoriesResponse>(loaded ? ApiRoute.memories.waiting() : null);
  const { reload } = waiting;

  useEffect(() => {
    if (!loaded) return;
    let last = Date.now();
    const refresh = () => {
      if (document.visibilityState !== 'visible' || Date.now() - last < REFRESH_MS) return;
      last = Date.now();
      void reload();
    };
    const timer = setInterval(refresh, REFRESH_MS);
    document.addEventListener('visibilitychange', refresh);
    return () => {
      clearInterval(timer);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, [loaded, reload]);

  return (
    <WaitingProposalsContext.Provider value={waiting}>{children}</WaitingProposalsContext.Provider>
  );
}

/** Supplies fixed proposals. For tests and stories, where there is no endpoint to read. */
export function StaticWaitingProposalsProvider({
  waiting,
  children,
}: {
  waiting: Partial<WaitingProposals>;
  children: ReactNode;
}) {
  return (
    <WaitingProposalsContext.Provider value={{ ...NOTHING_KNOWN, ...waiting }}>
      {children}
    </WaitingProposalsContext.Provider>
  );
}

export const useWaitingProposals = (): WaitingProposals => useContext(WaitingProposalsContext);
