/** /api/agents/factories: every factory with its agents and triggers, and a new one. */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { createFactory, listFactories } from '@keelgate/server/factories-client';
import type { FactoryWrite } from '@keelgate/shared/api';

export const GET = withAuth(async (_req, session) => {
  try {
    return NextResponse.json(await listFactories(session.accessToken));
  } catch (err) {
    return refusal(err);
  }
});

export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject<FactoryWrite>(req);
  try {
    return NextResponse.json(await createFactory(session.accessToken, body), { status: 201 });
  } catch (err) {
    return refusal(err);
  }
});
