'use client';

/** @tier 3 — runs-scoped. One page of tickets, read again while the tab shows, and the way through the pages. */

import { useCallback, useEffect, useState } from 'react';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import type { TicketPage } from '@keelgate/shared/api';

export const TICKETS_PAGE_SIZE = 25;
const REFRESH_MS = 10_000;

type Read = { page: TicketPage; error: null } | { page: null; error: string };

async function fetchPage(cursor: string | null): Promise<Read> {
  try {
    const res = await fetch(ApiRoute.runs.tickets(cursor, TICKETS_PAGE_SIZE), {
      cache: 'no-store',
    });
    const body = (await res.json().catch(() => ({}))) as { data?: TicketPage; message?: string };
    if (res.ok && body.data) return { page: body.data, error: null };
    return { page: null, error: loadErrorMessage(res.status, 'tickets', body.message) };
  } catch {
    return { page: null, error: 'Network error: could not reach the server.' };
  }
}

export function useTickets() {
  /** The cursors of the pages up to the one shown. The first page has none. */
  const [trail, setTrail] = useState<(string | null)[]>([null]);
  const cursor = trail.at(-1) ?? null;
  const [read, setRead] = useState<{
    cursor: string | null;
    page: TicketPage | null;
    error: string | null;
  }>();
  const [reloads, setReloads] = useState(0);

  useEffect(() => {
    // Only the newest read answers. The end of the effect drops those on their way.
    let latest = 0;
    const load = async () => {
      const mine = ++latest;
      const { page, error } = await fetchPage(cursor);
      if (latest !== mine) return;
      // What was read stays beside the error of a later read of the same page.
      setRead((known) => ({
        cursor,
        page: page ?? (known?.cursor === cursor ? known.page : null),
        error,
      }));
    };
    void load();
    const whenVisible = () => {
      if (document.visibilityState === 'visible') void load();
    };
    const timer = window.setInterval(whenVisible, REFRESH_MS);
    document.addEventListener('visibilitychange', whenVisible);
    return () => {
      latest = -1;
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', whenVisible);
    };
  }, [cursor, reloads]);

  const current = read && read.cursor === cursor ? read : null;
  const next = current?.page?.next_cursor ?? null;
  return {
    page: current?.page ?? null,
    error: current?.error ?? null,
    loading: current === null,
    reload: useCallback(() => setReloads((n) => n + 1), []),
    hasPrevious: trail.length > 1,
    hasNext: next !== null,
    previous: () => setTrail((t) => (t.length > 1 ? t.slice(0, -1) : t)),
    next: () => {
      if (next !== null) setTrail((t) => [...t, next]);
    },
  };
}
