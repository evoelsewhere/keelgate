import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { stopTrial } from '@keelgate/server/evals-client';

type Params = { id: string };

// POST /api/agents/eval-trials/{id}/stop ends a comparison. It then says nothing about the versions.
export const POST = withAuth<Params>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    return NextResponse.json(await stopTrial(session.accessToken, id));
  } catch (err) {
    return refusal(err);
  }
});
