/**
 * /api/integrations/github/setups/{id}/finish: creates the integration once the App is installed.
 *
 * POST 200 { data: GithubSetupFinish }  `connected` with the integration, or `waiting`
 *      401 { code: 'unauthorized', message }
 *      404, 409 { code, message }  no such setup, or the installation cannot be used
 *      502 { code: 'github_unreachable', message }
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { finishGithubSetup } from '../../../../../../(dashboard)/integrations/_services/integrations-server';

export const POST = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  return NextResponse.json({ data: await finishGithubSetup(session.accessToken, id) });
});
