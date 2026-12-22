/**
 * /api/agents/runs/[runId]/events: SSE proxy for one run's events.
 *
 * GET ?after=<seq>
 */
import 'server-only';

import { type NextRequest } from 'next/server';

import { withAuth } from '@keelgate/server/route-helpers';
import { openRunEventStream } from '@keelgate/server/agents-client';
import { proxySse } from '@keelgate/server/sse-proxy';

type Params = { runId: string };

export const GET = withAuth(
  async (req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { runId } = await (context?.params ?? Promise.resolve({ runId: '' }));
    return proxySse(
      req,
      (lastEventId, signal) => openRunEventStream(session.accessToken, runId, lastEventId, signal),
      'Failed to connect to event stream',
    );
  },
);
