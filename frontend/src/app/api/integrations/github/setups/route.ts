/**
 * /api/integrations/github/setups: starts creating a GitHub integration.
 *
 * POST { name, organization }  `organization` "" is the person's own account
 *      201 { data: GithubSetupStart }
 *      400 { code: 'bad_request', message }
 *      401 { code: 'unauthorized', message }
 *      403, 409 { code, message }  authoring is off, or the name or owner is taken
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { startGithubSetup } from '../../../../(dashboard)/integrations/_services/integrations-server';

export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject(req);
  const data = await startGithubSetup(session.accessToken, body);
  return NextResponse.json({ data }, { status: 201 });
});
