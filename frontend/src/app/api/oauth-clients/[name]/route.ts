/** PATCH changes and DELETE removes one of /api/oauth-clients. */
import 'server-only';

import { forwardItem } from '@keelgate/server/console-items';
import { segment } from '@keelgate/server/path-segment';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';

type Params = { name: string };

export const PATCH = withAuth<Params>(async (req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  return forwardItem(`/api/v1/oauth-clients/${segment(name)}`, {
    accessToken: session.accessToken,
    method: 'PATCH',
    body: await readJsonObject(req),
  });
});

export const DELETE = withAuth<Params>(async (_req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  return forwardItem(`/api/v1/oauth-clients/${segment(name)}`, {
    accessToken: session.accessToken,
    method: 'DELETE',
  });
});
