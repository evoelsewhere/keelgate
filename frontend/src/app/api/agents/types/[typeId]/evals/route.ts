import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { readEvals } from '@keelgate/server/evals-client';

type Params = { typeId: string };

// GET /api/agents/types/{typeId}/evals returns the agent's cases, its latest comparisons and its gate.
export const GET = withAuth<Params>(async (_req, session, context) => {
  const { typeId } = await (context?.params ?? Promise.resolve({ typeId: '' }));
  try {
    return NextResponse.json(await readEvals(session.accessToken, typeId));
  } catch (err) {
    return refusal(err);
  }
});
