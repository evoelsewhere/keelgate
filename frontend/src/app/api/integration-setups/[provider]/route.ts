/**
 * /api/integration-setups/{provider}: starts connecting Slack, GitLab, Plane, Atlassian or
 * ServiceNow. The route is not under /api/integrations, where a segment is an integration's name.
 *
 * POST { name }
 *      201 { data: ProviderSetup }  with the addresses to copy
 *      401 { code: 'unauthorized', message }
 *      403, 404, 409 { code, message }  authoring is off, no such provider, or the name is taken
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { startProviderSetup } from '../../../(dashboard)/integrations/_services/integrations-server';

export const POST = withAuth<{ provider: string }>(async (req, session, context) => {
  const { provider } = await (context?.params ?? Promise.resolve({ provider: '' }));
  const body = await readJsonObject(req);
  const data = await startProviderSetup(session.accessToken, provider, body);
  return NextResponse.json({ data }, { status: 201 });
});
