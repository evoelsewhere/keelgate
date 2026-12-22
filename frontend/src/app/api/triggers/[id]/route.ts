import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { updateTrigger, deleteTrigger } from '@keelgate/server/triggers-client';
import type { TriggerUpdateRequest } from '@keelgate/shared/api';

type Params = { id: string };

// PATCH /api/triggers/[id] — edit a trigger's mutable fields.
export const PATCH = withAuth(
  async (req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
    const body = await readJsonObject<TriggerUpdateRequest>(req);
    const updated = await updateTrigger(session.accessToken, id, body);
    return NextResponse.json({ data: updated });
  },
);

// DELETE /api/triggers/[id] — delete a trigger (204).
export const DELETE = withAuth(
  async (_req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
    await deleteTrigger(session.accessToken, id);
    return new NextResponse(null, { status: 204 });
  },
);
