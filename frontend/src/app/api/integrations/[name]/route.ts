/**
 * /api/integrations/{name}: BFF proxy for one integration.
 *
 * GET    200 { data: Integration }
 * PUT    { version, display_name, tools, feedback, account_linking }  200 { data: Integration }
 * DELETE 204
 *     401 { code: 'unauthorized', message }
 *     404 { code: 'not_found', message }
 *     409 { code, message }  declared in a file, or changed by someone else
 *     4xx, 5xx { code, message }  the upstream refusal or failure
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import {
  deleteIntegration,
  loadIntegration,
  updateIntegration,
} from '../../../(dashboard)/integrations/_services/integrations-server';

export const GET = withAuth<{ name: string }>(async (_req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  return NextResponse.json({ data: await loadIntegration(session.accessToken, name) });
});

export const PUT = withAuth<{ name: string }>(async (req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  const body = await readJsonObject(req);
  return NextResponse.json({ data: await updateIntegration(session.accessToken, name, body) });
});

export const DELETE = withAuth<{ name: string }>(async (_req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  await deleteIntegration(session.accessToken, name);
  return new NextResponse(null, { status: 204 });
});
