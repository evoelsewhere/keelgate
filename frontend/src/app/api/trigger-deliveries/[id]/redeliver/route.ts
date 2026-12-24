import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { redeliverDelivery, type RedeliverRequest } from '@keelgate/server/triggers-client';

type Params = { id: string };

// POST /api/trigger-deliveries/[id]/redeliver — replay a delivery (202).
//
// The response names a NEW delivery id: a replay is a fresh arrival that
// references the one it replays, so the caller follows the new id to see what
// it did rather than watching the original change. A `trigger_id` in the body
// replays it for that trigger alone.
export const POST = withAuth(
  async (req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
    const { trigger_id } = await readJsonObject<RedeliverRequest>(req, { optional: true });
    const result = await redeliverDelivery(
      session.accessToken,
      id,
      trigger_id === undefined ? {} : { trigger_id },
    );
    return NextResponse.json({ data: result }, { status: 202 });
  },
);
