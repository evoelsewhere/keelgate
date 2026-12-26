import 'server-only';
import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { setEvalGate } from '@keelgate/server/evals-client';
import type { EvalGate } from '@keelgate/shared/api';

type Params = { typeId: string };

// PUT /api/agents/types/{typeId}/evals/gate sets what happens to a version that no comparison tried.
export const PUT = withAuth<Params>(async (req, session, context) => {
  const { typeId } = await (context?.params ?? Promise.resolve({ typeId: '' }));
  const body = await readJsonObject<{ gate: EvalGate }>(req);
  try {
    await setEvalGate(session.accessToken, typeId, body);
    return new NextResponse(null, { status: 204 });
  } catch (err) {
    return refusal(err);
  }
});
