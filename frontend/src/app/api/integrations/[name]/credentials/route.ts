/**
 * /api/integrations/{name}/credentials: replaces credentials of a console integration. The body
 * carries a key, so it is not logged and no answer repeats it.
 *
 * PUT { version, private_key?, webhook_secret?, comment_token?, remove_comment_token? }
 *     200 { data: Integration }
 *     400 { code, message }  the key is refused
 *     401 { code: 'unauthorized', message }
 *     403, 404, 409 { code, message }
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { replaceIntegrationCredentials } from '../../../../(dashboard)/integrations/_services/integrations-server';

export const PUT = withAuth<{ name: string }>(async (req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  const body = await readJsonObject(req);
  return NextResponse.json({
    data: await replaceIntegrationCredentials(session.accessToken, name, body),
  });
});
