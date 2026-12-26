import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { prepareCase } from '@keelgate/server/evals-client';

type Params = { id: string };

// POST /api/agents/eval-cases/{id}/prepare makes the folder of a case again.
export const POST = withAuth<Params>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    return NextResponse.json(await prepareCase(session.accessToken, id), { status: 202 });
  } catch (err) {
    return refusal(err);
  }
});
