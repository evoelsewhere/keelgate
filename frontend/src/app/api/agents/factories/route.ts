/** GET /api/agents/factories: every factory with its agents and triggers. */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { listFactories } from '@keelgate/server/factories-client';

export const GET = withAuth(async (_req, session) => {
  try {
    return NextResponse.json(await listFactories(session.accessToken));
  } catch (err) {
    return refusal(err);
  }
});
