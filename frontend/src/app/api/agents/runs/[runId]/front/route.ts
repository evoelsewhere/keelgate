import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { agentsClient } from '@keelgate/server/agents-client';
import { ApiError } from '@keelgate/server/client';
import { segment } from '@keelgate/server/path-segment';
import type { QueuedRun } from '@keelgate/shared/api';

type Params = { runId: string };

/** POST /api/agents/runs/{runId}/front moves a queued run to the front of the organization's queue. */
export const POST = withAuth(
  async (_req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { runId } = await (context?.params ?? Promise.resolve({ runId: '' }));
    try {
      const moved = await agentsClient(session.accessToken).post<{
        run: QueuedRun;
        moved: boolean;
      }>(`/api/v1/runs/${segment(runId)}/front`, null);
      return NextResponse.json(moved);
    } catch (err) {
      if (err instanceof ApiError) {
        return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
      }
      throw err;
    }
  },
);
