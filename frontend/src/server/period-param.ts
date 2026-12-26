import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import type { AgentInsightsPeriod } from '@keelgate/shared/api';

const PERIODS: readonly string[] = ['24h', '7d', '30d', '90d'];

/** The `period` of a request, 7d without one, or the 400 that refuses another value. */
export function periodParam(req: NextRequest): AgentInsightsPeriod | NextResponse {
  const period = req.nextUrl.searchParams.get('period') ?? '7d';
  return PERIODS.includes(period)
    ? (period as AgentInsightsPeriod)
    : NextResponse.json(
        { code: 'invalid_param', message: 'period must be one of 24h, 7d, 30d, 90d' },
        { status: 400 },
      );
}
