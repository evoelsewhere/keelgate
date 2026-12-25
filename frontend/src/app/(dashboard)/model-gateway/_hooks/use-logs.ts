'use client';

// ── useLogs hook ──────────────────────────────────────────────────────────────
//
// Owns all state for the model-gateway Logs page. The shape is expressed as an
// explicit interface (`LogsStateShape`) that doubles as the upgrade contract:
// when this feature graduates to Zustand, the store's state + actions must
// satisfy this same interface so callers need zero changes.
//
// Pagination uses cursor-based navigation. The hook maintains an internal
// cursor stack: advancing pushes the current `nextCursor` onto the stack;
// going back pops it. Changing a filter resets the stack.

import { useState, useCallback, useRef } from 'react';
import { fetchUsage } from '../_services/usage-api';
import type { InferenceUsageRecord, UsageScope } from '../_types';
import type { PAT } from '@keelgate/shared/api';

// ── State shape ───────────────────────────────────────────────────────────────

export type LoadStatus = 'idle' | 'loading' | 'success' | 'error';

/** What the gateway narrows the list by, as opposed to the search of the loaded page. */
export interface LogsFilter {
  /** An API key (PAT UUID). */
  key?: string;
  /** An agent's slug. */
  agent?: string;
  /** Results, as the gateway's `status` filter takes them. */
  status?: string;
}

export interface LogsStateShape {
  // ── data ────────────────────────────────────────────────────────────────────
  records: InferenceUsageRecord[];
  hasNextPage: boolean;
  nextCursor: string | null;
  hasPrevPage: boolean;
  /** Whose requests these are, as the gateway decided. */
  scope: UsageScope;
  pats: PAT[];
  status: LoadStatus;
  error: string | null;

  // ── actions ─────────────────────────────────────────────────────────────────
  /**
   * Re-fetch usage records from the BFF, narrowed by `filter`. Resets pagination
   * to the first page.
   */
  refresh: (filter?: LogsFilter) => Promise<void>;
  /** Advance to the next page. No-op if `hasNextPage` is false. */
  goNext: () => Promise<void>;
  /** Go back to the previous page. No-op if `hasPrevPage` is false. */
  goPrev: () => Promise<void>;
}

// ── Hook ──────────────────────────────────────────────────────────────────────

/**
 * useLogs
 *
 * Manages the full state for the Logs page. Accepts `initialData` from the
 * RSC parent — the RSC fetches on the server and passes the result down so
 * the client renders immediately without a loading flash.
 *
 * Calling `refresh(filter?)` triggers a fresh client-side fetch (e.g. after the
 * user changes a filter or manually reloads the tab) and resets the
 * cursor stack to page 1.
 */
export function useLogs(
  initialRecords: InferenceUsageRecord[],
  initialHasNextPage: boolean,
  initialNextCursor: string | null,
  initialPats: PAT[],
  initialError: string | null = null,
  initialScope: UsageScope = 'personal',
  initialFilter: LogsFilter = {},
): LogsStateShape {
  const [records, setRecords] = useState<InferenceUsageRecord[]>(initialRecords);
  const [hasNextPage, setHasNextPage] = useState<boolean>(initialHasNextPage);
  const [nextCursor, setNextCursor] = useState<string | null>(initialNextCursor);
  const [scope, setScope] = useState<UsageScope>(initialScope);
  const [pats, setPats] = useState<PAT[]>(initialPats);
  const [status, setStatus] = useState<LoadStatus>(
    initialError ? 'error' : initialRecords.length > 0 ? 'success' : 'idle',
  );
  const [error, setError] = useState<string | null>(initialError);

  // Cursor stack for previous-page navigation. Each entry is the nextCursor
  // value used to reach the current page — popping it goes back one page.
  const cursorStack = useRef<string[]>([]);
  const [hasPrevPage, setHasPrevPage] = useState<boolean>(false);

  // Active filter, tracked so goNext/goPrev can pass it through.
  const active = useRef<LogsFilter>(initialFilter);

  // The filter that the records on screen were read with.
  const shown = useRef<LogsFilter>(initialFilter);
  // The newest request. The answer of an older one is dropped, as its filter is no longer chosen.
  const newest = useRef(0);

  const load = useCallback(
    async (filter: LogsFilter, cursor: string | undefined): Promise<boolean> => {
      const request = ++newest.current;
      setStatus('loading');
      setError(null);

      const result = await fetchUsage({ ...filter, cursor });
      if (request !== newest.current) return true;

      if (result.error) {
        setError(result.error);
        setStatus('error');
        return false;
      } else {
        shown.current = filter;
        setRecords(result.records);
        setHasNextPage(result.hasNextPage);
        setNextCursor(result.nextCursor);
        setScope(result.scope);
        setPats(result.pats);
        setStatus('success');
        return true;
      }
    },
    [],
  );

  const refresh = useCallback(
    async (filter: LogsFilter = {}) => {
      active.current = filter;
      cursorStack.current = [];
      setHasPrevPage(false);
      const ok = await load(filter, undefined);
      const { key, agent, status: results } = shown.current;
      if (ok || (key === filter.key && agent === filter.agent && results === filter.status)) return;
      // The rows and the cursor are those of another filter.
      setRecords([]);
      setHasNextPage(false);
      setNextCursor(null);
    },
    [load],
  );

  const goNext = useCallback(async () => {
    if (!nextCursor) return;
    const prevStack = [...cursorStack.current];
    cursorStack.current.push(nextCursor);
    setHasPrevPage(true);
    const ok = await load(active.current, nextCursor);
    if (!ok) {
      cursorStack.current = prevStack;
      setHasPrevPage(prevStack.length > 0);
    }
  }, [nextCursor, load]);

  const goPrev = useCallback(async () => {
    if (cursorStack.current.length === 0) return;
    cursorStack.current.pop();
    const prevCursor = cursorStack.current[cursorStack.current.length - 1];
    setHasPrevPage(cursorStack.current.length > 0);
    await load(active.current, prevCursor);
  }, [load]);

  return {
    records,
    hasNextPage,
    nextCursor,
    hasPrevPage,
    scope,
    pats,
    status,
    error,
    refresh,
    goNext,
    goPrev,
  };
}
