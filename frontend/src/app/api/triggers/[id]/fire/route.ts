import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { fireTrigger } from '@keelgate/server/triggers-client';
import type { TriggerFireRequest } from '@keelgate/shared/api';

type Params = { id: string };

// POST /api/triggers/[id]/fire — fire a manual trigger (202).
export const POST = withAuth(
  async (req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
    const body = await readJsonObject<TriggerFireRequest>(req, { optional: true });
    const result = await fireTrigger(session.accessToken, id, body);
    return NextResponse.json({ data: result }, { status: 202 });
  },
);
