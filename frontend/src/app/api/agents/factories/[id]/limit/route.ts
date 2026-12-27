/** /api/agents/factories/{id}/limit: what the agents of a factory may use and cost. */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { getLimit, setLimit } from '@keelgate/server/factories-client';
import type { FactoryLimit } from '@keelgate/shared/api';

export const GET = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    return NextResponse.json(await getLimit(session.accessToken, id));
  } catch (err) {
    return refusal(err);
  }
});

export const PUT = withAuth<{ id: string }>(async (req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  const body = await readJsonObject<{ limit: FactoryLimit | null; stop_agents?: boolean }>(req);
  try {
    return NextResponse.json(await setLimit(session.accessToken, id, body));
  } catch (err) {
    return refusal(err);
  }
});
