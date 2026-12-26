import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { timeZoneOf } from '@keelgate/lib/time-zone';
import { fetchRunFailures } from '@keelgate/server/agents-client';
import { periodParam } from '@keelgate/server/period-param';

/**
 * GET /api/agents/runs/failures?period=24h|7d|30d|90d
 *
 * Why the runs the caller may read failed over the period.
 */
export const GET = withAuth(async (req, session) => {
  const period = periodParam(req);
  if (period instanceof NextResponse) return period;
  return NextResponse.json({
    data: await fetchRunFailures(session.accessToken, period, timeZoneOf(req.cookies)),
  });
});
