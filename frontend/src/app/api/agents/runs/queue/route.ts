import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchQueuedRuns } from '@keelgate/server/agents-client';
import { ApiError } from '@keelgate/server/client';

/**
 * GET /api/agents/runs/queue?run_id=
 *
 * The queued runs the caller may read, in line, and what each waits for. `run_id` may repeat. `total` counts
 * them all, also those past the 200 that are returned.
 */
export const GET = withAuth(async (req: NextRequest, session) => {
  try {
    const queue = await fetchQueuedRuns(
      session.accessToken,
      req.nextUrl.searchParams.getAll('run_id'),
    );
    return NextResponse.json({ data: queue?.runs ?? [], total: queue?.total ?? 0 });
  } catch (err) {
    if (err instanceof ApiError) {
      return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
    }
    throw err;
  }
});
