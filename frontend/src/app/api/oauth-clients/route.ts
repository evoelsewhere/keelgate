/** POST /api/oauth-clients: adds one. The body goes to keelgate-agents as sent; it validates it. */
import 'server-only';

import { forwardItem } from '@keelgate/server/console-items';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';

export const POST = withAuth(async (req, session) =>
  forwardItem('/api/v1/oauth-clients', {
    accessToken: session.accessToken,
    method: 'POST',
    body: await readJsonObject(req),
  }),
);
