import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { timeZoneOf } from '@keelgate/lib/time-zone';
import { periodParam } from '@keelgate/server/period-param';
import { fetchModelHealthFromGateway } from '../../../(dashboard)/model-gateway/_services/analytics-server';

/**
 * GET /api/analytics/model-health?period=24h|7d|30d|90d
 *
 * How the organization's model calls went: over time, by model, and why some failed.
 */
export const GET = withAuth(async (req, session) => {
  const period = periodParam(req);
  if (period instanceof NextResponse) return period;
  const result = await fetchModelHealthFromGateway(
    session.accessToken,
    period,
    timeZoneOf(req.cookies),
  );
  if (!result.ok)
    return NextResponse.json(
      { code: 'upstream_error', message: 'Failed to load the model health' },
      { status: result.status >= 500 ? 502 : result.status },
    );
  return NextResponse.json({ data: result.data });
});
