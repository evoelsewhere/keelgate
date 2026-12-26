import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { runConfiguration } from '@keelgate/server/configurations-client';

type Params = { runId: string };

// GET /api/agents/runs/{runId}/configuration returns what the run was started with. A run with nothing to show answers 404.
// keelgate-agents checks that the caller may read the run and its agent.
export const GET = withAuth<Params>(async (_req, session, context) => {
  const { runId } = await (context?.params ?? Promise.resolve({ runId: '' }));
  try {
    return NextResponse.json(await runConfiguration(session.accessToken, runId));
  } catch (err) {
    return refusal(err);
  }
});
