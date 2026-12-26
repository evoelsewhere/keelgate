import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { readTrial } from '@keelgate/server/evals-client';

type Params = { id: string };

// GET /api/agents/eval-trials/{id} returns a comparison with its results.
export const GET = withAuth<Params>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    return NextResponse.json(await readTrial(session.accessToken, id));
  } catch (err) {
    return refusal(err);
  }
});
