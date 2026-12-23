/**
 * /api/trigger-retention: how long this organization's delivery payloads are kept.
 *
 * GET                    200 { data: TriggerRetention }
 * PUT { payload_days }   200 { data: TriggerRetention }
 *     4xx { code, message }  the upstream refusal
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { getRetention, setRetention } from '@keelgate/server/triggers-client';

export const GET = withAuth(async (_req, session) =>
  NextResponse.json({ data: await getRetention(session.accessToken) }),
);

export const PUT = withAuth(async (req, session) => {
  const body = await readJsonObject<{ payload_days?: unknown }>(req);
  const days = body.payload_days;
  if (typeof days !== 'number' || !Number.isInteger(days)) {
    return NextResponse.json(
      { code: 'validation_error', message: 'payload_days must be a whole number' },
      { status: 400 },
    );
  }
  return NextResponse.json({ data: await setRetention(session.accessToken, days) });
});
