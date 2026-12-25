import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { agentsClient } from '@keelgate/server/agents-client';
import { ApiError } from '@keelgate/server/client';
import { segment } from '@keelgate/server/path-segment';
import type { Run } from '@keelgate/shared/api';

type Params = { runId: string };

/** Starts a new run of a failed run's agent with the same first message, as the caller. */
export const POST = withAuth(
  async (_req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { runId } = await (context?.params ?? Promise.resolve({ runId: '' }));
    try {
      const run = await agentsClient(session.accessToken).post<Run>(
        `/api/v1/runs/${segment(runId)}/run-again`,
        null,
      );
      return NextResponse.json({ data: run }, { status: 201 });
    } catch (err) {
      if (err instanceof ApiError) {
        return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
      }
      throw err;
    }
  },
);
