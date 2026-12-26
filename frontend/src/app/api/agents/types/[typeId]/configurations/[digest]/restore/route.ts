import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { restoreConfiguration } from '@keelgate/server/configurations-client';

type Params = { typeId: string; digest: string };

// POST /api/agents/types/{typeId}/configurations/{digest}/restore gives the agent the instructions,
// model, effort and harness of that version. keelgate-agents applies the checks of any edit.
export const POST = withAuth<Params>(async (_req, session, context) => {
  const { typeId, digest } = await (context?.params ?? Promise.resolve({ typeId: '', digest: '' }));
  try {
    return NextResponse.json(await restoreConfiguration(session.accessToken, typeId, digest));
  } catch (err) {
    return refusal(err);
  }
});
