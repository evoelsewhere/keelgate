// Client-side calls to the run list and run stats BFF routes. Never calls keelgate-agents directly.

import { loadErrorMessage } from '@keelgate/lib/load-error';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { AgentRunStats, RunsPageResponse } from '@keelgate/shared/api';
import type { FeedPage } from '../_lib/runs-feed';

/** One page of runs for the query. Returns the error as a sentence, never throws. */
export async function fetchRunsPage(
  params: URLSearchParams,
): Promise<{ page: FeedPage | null; error: string | null }> {
  let res: Response;
  try {
    res = await fetch(`${ApiRoute.runs.list()}?${params.toString()}`, { cache: 'no-store' });
  } catch {
    return { page: null, error: 'Network error: could not reach the server.' };
  }
  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as { message?: string };
    return { page: null, error: loadErrorMessage(res.status, 'runs', body.message) };
  }
  try {
    const body = (await res.json()) as RunsPageResponse;
    return { page: { runs: body.data ?? [], nextCursor: body.next_cursor ?? null }, error: null };
  } catch {
    return { page: null, error: 'The server sent a response the page could not read.' };
  }
}

/** The counts of the runs the viewer may read, or null when they cannot be read. */
export async function fetchRunCounts(): Promise<AgentRunStats | null> {
  try {
    const res = await fetch(ApiRoute.runs.stats('24h'), { cache: 'no-store' });
    if (!res.ok) return null;
    return ((await res.json()) as { data: AgentRunStats | null }).data;
  } catch {
    return null;
  }
}

/** Opens the live run list for the filters; `after` in the params resumes past that seq. */
export function openRunsStream(params: URLSearchParams): EventSource {
  return new EventSource(ApiRoute.runs.stream(params));
}
