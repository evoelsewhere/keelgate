// ── Usage API service ─────────────────────────────────────────────────────────
//
// Client-side fetch helper. Calls the BFF route handler at /api/usage — never
// the Go backend directly (which is server-only via keelgateClient).

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { InferenceUsageRecord, UsageScope } from '../_types';
import type { PAT } from '@keelgate/shared/api';

export interface FetchUsageResult {
  records: InferenceUsageRecord[];
  hasNextPage: boolean;
  nextCursor: string | null;
  scope: UsageScope;
  pats: PAT[];
  error: string | null;
}

/**
 * Fetch usage records from the BFF proxy route.
 *
 * Pass an optional `key` (PAT UUID) to filter by a specific API key, an optional
 * `agent` (slug), an optional `status` (results, comma-separated) and an optional `cursor` for
 * cursor-based pagination.
 *
 * Returns a normalised result object — never throws — so callers can
 * pattern-match on `error` without a try/catch at every call site.
 */
export async function fetchUsage(params?: {
  key?: string;
  agent?: string;
  status?: string;
  cursor?: string;
}): Promise<FetchUsageResult> {
  const empty = {
    records: [],
    hasNextPage: false,
    nextCursor: null,
    scope: 'personal' as const,
    pats: [],
  };

  let res: Response;
  try {
    res = await fetch(ApiRoute.usage.GET(params), { cache: 'no-store' });
  } catch {
    return { ...empty, error: 'Network error: could not reach the server.' };
  }

  if (!res.ok) {
    let message = `Request failed (${res.status})`;
    try {
      const body = (await res.json()) as { message?: string };
      if (body.message) message = body.message;
    } catch {
      // ignore parse errors; keep the status-code message
    }
    return { ...empty, error: message };
  }

  const data = (await res.json()) as {
    records: InferenceUsageRecord[];
    hasNextPage: boolean;
    nextCursor: string | null;
    scope?: UsageScope;
    pats: PAT[];
  };
  return {
    records: data.records ?? [],
    hasNextPage: data.hasNextPage ?? false,
    nextCursor: data.nextCursor ?? null,
    scope: data.scope ?? 'personal',
    pats: data.pats ?? [],
    error: null,
  };
}
