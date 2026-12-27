/** GET /api/agents/factories/{id}: one factory with its agents and triggers. */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { getFactory } from '@keelgate/server/factories-client';

export const GET = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    return NextResponse.json(await getFactory(session.accessToken, id));
  } catch (err) {
    return refusal(err);
  }
});
