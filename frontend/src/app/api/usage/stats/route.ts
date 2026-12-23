import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchUsageStats } from '../../../(dashboard)/model-gateway/_services/usage-server';

/** How many requests one of the caller's keys has made, by the key's id. */
export const GET = withAuth(async (req: NextRequest, session) => {
  const token = req.nextUrl.searchParams.get('token');
  if (!token) {
    return NextResponse.json(
      { code: 'invalid_request', message: 'token is required' },
      { status: 400 },
    );
  }
  const result = await fetchUsageStats(session.accessToken);
  if (!result.ok) {
    console.error(`[GET /api/usage/stats] upstream error ${result.status}: ${result.message}`);
    return NextResponse.json(
      { code: 'upstream_error', message: 'Failed to load usage from the inference gateway' },
      { status: result.status >= 500 ? 502 : result.status },
    );
  }
  const stat = result.stats.find((s) => s.token_id === token);
  return NextResponse.json({ requests: stat?.request_count ?? 0 });
});
