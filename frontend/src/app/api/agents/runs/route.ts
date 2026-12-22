import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { ApiError } from '@keelgate/server/client';
import { listRunsWithNames, pickRunsPageParams } from '@keelgate/server/services/runs-server';

// GET /api/agents/runs with the run list filters, limit and cursor returns one page of runs.
export const GET = withAuth(async (req, session) => {
  try {
    const params = pickRunsPageParams(new URL(req.url).searchParams);
    return NextResponse.json(await listRunsWithNames(session.accessToken, params));
  } catch (err) {
    if (err instanceof ApiError) {
      return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
    }
    throw err;
  }
});
