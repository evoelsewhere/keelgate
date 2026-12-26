import 'server-only';
import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { beginTrial } from '@keelgate/server/evals-client';
import type { TrialWrite } from '@keelgate/shared/api';

type Params = { typeId: string };

// POST /api/agents/types/{typeId}/evals/trials begins a comparison. It spends money up to its limit.
export const POST = withAuth<Params>(async (req, session, context) => {
  const { typeId } = await (context?.params ?? Promise.resolve({ typeId: '' }));
  const body = await readJsonObject<TrialWrite>(req);
  try {
    return NextResponse.json(await beginTrial(session.accessToken, typeId, body), { status: 201 });
  } catch (err) {
    return refusal(err);
  }
});
