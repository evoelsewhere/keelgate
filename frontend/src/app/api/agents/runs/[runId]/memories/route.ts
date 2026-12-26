import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { runMemories } from '@keelgate/server/memories-client';

type Params = { runId: string };

// GET /api/agents/runs/{runId}/memories returns the memories the run got, as it got them, and the one it proposed.
// keelgate-agents checks that the caller may read the run and its agent.
export const GET = withAuth<Params>(async (_req, session, context) => {
  const { runId } = await (context?.params ?? Promise.resolve({ runId: '' }));
  try {
    return NextResponse.json(await runMemories(session.accessToken, runId));
  } catch (err) {
    return refusal(err);
  }
});
