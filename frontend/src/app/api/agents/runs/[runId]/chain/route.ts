import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchRunLinkChain } from '@keelgate/server/agents-client';
import { ApiError } from '@keelgate/server/client';

type Params = { runId: string };

// GET /api/agents/runs/{runId}/chain returns the runs of the run's link chain the caller may read.
// keelgate-agents applies the run read check and the run list's visibility rules.
export const GET = withAuth(
  async (_req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { runId } = await (context?.params ?? Promise.resolve({ runId: '' }));
    try {
      return NextResponse.json(
        (await fetchRunLinkChain(session.accessToken, runId)) ?? { runs: [], linked_by: null },
      );
    } catch (err) {
      if (err instanceof ApiError) {
        return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
      }
      throw err;
    }
  },
);
