/** GET /api/agents/repository-imports/{id}/activity: where its tickets are and how each step did. */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { getActivity } from '@keelgate/server/repository-imports-client';

export const GET = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    return NextResponse.json(await getActivity(session.accessToken, id));
  } catch (err) {
    return refusal(err);
  }
});
