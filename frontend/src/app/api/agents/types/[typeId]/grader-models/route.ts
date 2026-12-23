/** GET /api/agents/types/{typeId}/grader-models lists the models a Grader of the agent can ask. */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { listGraderModels } from '@keelgate/server/graders-client';

export const GET = withAuth<{ typeId: string }>(async (_req, session, context) => {
  const { typeId } = await (context?.params ?? Promise.resolve({ typeId: '' }));
  try {
    return NextResponse.json(
      (await listGraderModels(session.accessToken, typeId)) ?? { models: [] },
    );
  } catch (err) {
    return refusal(err);
  }
});
