'use client';

// ── LogsContext ───────────────────────────────────────────────────────────────
//
// Provides the LogsStateShape to any component inside the logs page tree
// without prop-drilling. The RSC page passes initial data to `LogsProvider`
// which bootstraps `useLogs` synchronously — no useEffect hydration flash.

import { createContext, useContext } from 'react';
import { useLogs } from '../_hooks/use-logs';
import type { LogsFilter, LogsStateShape } from '../_hooks/use-logs';
import type { InferenceUsageRecord, UsageScope } from '../_types';
import type { PAT } from '@keelgate/shared/api';

// ── Context ───────────────────────────────────────────────────────────────────

const LogsContext = createContext<LogsStateShape | null>(null);

// ── Provider ──────────────────────────────────────────────────────────────────

interface LogsProviderProps {
  initialRecords: InferenceUsageRecord[];
  initialHasNextPage: boolean;
  initialNextCursor: string | null;
  initialPats: PAT[];
  initialError: string | null;
  initialScope?: UsageScope;
  /** The filter the initial records were read with. */
  initialFilter?: LogsFilter;
  children: React.ReactNode;
}

export function LogsProvider({
  initialRecords,
  initialHasNextPage,
  initialNextCursor,
  initialPats,
  initialError,
  initialScope,
  initialFilter,
  children,
}: LogsProviderProps) {
  const state = useLogs(
    initialRecords,
    initialHasNextPage,
    initialNextCursor,
    initialPats,
    initialError,
    initialScope,
    initialFilter,
  );
  return <LogsContext.Provider value={state}>{children}</LogsContext.Provider>;
}

// ── Consumer hook ─────────────────────────────────────────────────────────────

/**
 * useLogsContext
 *
 * Must be called inside a `<LogsProvider>` subtree. Throws a clear error
 * if called outside to prevent silent null-access bugs.
 */
export function useLogsContext(): LogsStateShape {
  const ctx = useContext(LogsContext);
  if (!ctx) {
    throw new Error('useLogsContext must be used inside <LogsProvider>');
  }
  return ctx;
}
