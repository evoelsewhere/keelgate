/**
 * /api/integrations/github/setups/exchange: hands GitHub's `code` and `state` to keelgate-agents.
 * Neither is logged or repeated in an answer.
 *
 * POST { state, code }
 *      200 { data: GithubSetupExchange }
 *      401 { code: 'unauthorized', message }
 *      404 { code, message }  the setup is unknown, expired or used
 *      502 { code: 'github_unreachable', message }
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { exchangeGithubSetup } from '../../../../../(dashboard)/integrations/_services/integrations-server';

export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject(req);
  return NextResponse.json({ data: await exchangeGithubSetup(session.accessToken, body) });
});
