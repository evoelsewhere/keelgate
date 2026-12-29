'use client';

/**
 * @tier 3 — run-page-scoped. Provides the run's state and actions to the run page tree, in two
 * speeds: the thread draws every word the agent writes, everything else only what else changes.
 * Promote only if a second feature needs it.
 */

import { createContext, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { useRun, type UseRunReturn } from '../_hooks/use-run';
import { isCalm } from '../_lib/calm-run';

type Actions = Pick<
  UseRunReturn,
  'addHumanMessage' | 'interruptRun' | 'endRun' | 'reconnect' | 'retryLoad'
>;

const RunContext = createContext<UseRunReturn | null>(null);
const LiveTurnsContext = createContext<Pick<UseRunReturn, 'turns' | 'isStreaming' | 'run'> | null>(
  null,
);

export function RunProvider({
  slug,
  runId,
  children,
}: {
  slug: string;
  runId: string;
  children: React.ReactNode;
}) {
  const live = useRun(runId, slug);
  const [calm, setCalm] = useState(live);
  if (!isCalm(calm, live)) setCalm(live);

  // The actions are those of the latest render and keep their identity.
  const latest = useRef<Actions>(live);
  useEffect(() => {
    latest.current = live;
  });
  const [actions] = useState<Actions>(() => ({
    addHumanMessage: (...args) => latest.current.addHumanMessage(...args),
    interruptRun: () => latest.current.interruptRun(),
    endRun: () => latest.current.endRun(),
    reconnect: () => latest.current.reconnect(),
    retryLoad: () => latest.current.retryLoad(),
  }));

  const value = useMemo(() => ({ ...calm, ...actions }), [calm, actions]);
  return (
    <RunContext.Provider value={value}>
      <LiveTurnsContext.Provider value={live}>{children}</LiveTurnsContext.Provider>
    </RunContext.Provider>
  );
}

/**
 * The run without the latest words: `turns` holds the element that is being written as it was when
 * something else last changed. `useLiveTurns` has them all.
 */
export function useRunContext(): UseRunReturn {
  const ctx = useContext(RunContext);
  if (!ctx) {
    throw new Error('useRunContext must be used inside <RunProvider>');
  }
  return ctx;
}

/** The turns with every word. Draws again with each one, so only the thread reads it. */
export function useLiveTurns() {
  const ctx = useContext(LiveTurnsContext);
  if (!ctx) {
    throw new Error('useLiveTurns must be used inside <RunProvider>');
  }
  return ctx;
}
