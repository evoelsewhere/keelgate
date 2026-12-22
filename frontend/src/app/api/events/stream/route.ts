/**
 * /api/events/stream: SSE proxy for the live event stream.
 *
 * GET ?category=&type=&agent=&principal=&after=<seq>
 */
import 'server-only';

import { withAuth } from '@keelgate/server/route-helpers';
import { openEventStream } from '@keelgate/server/events-client';
import { proxySse } from '@keelgate/server/sse-proxy';
import { STREAM_PARAMS, pickParams } from '../../../(dashboard)/events/_services/events-server';

export const GET = withAuth((req, session) =>
  proxySse(
    req,
    (lastEventId, signal) =>
      openEventStream(
        session.accessToken,
        pickParams(req.nextUrl.searchParams, STREAM_PARAMS),
        lastEventId,
        signal,
      ),
    'Failed to connect to the event stream',
  ),
);
