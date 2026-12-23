/**
 * /api/skills/plugins/[source]/[name]: one plugin with its parts and files.
 *
 * GET 200 { data: PluginDetail }
 *     4xx, 502 { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchPlugin } from '@keelgate/server/skills-client';

export const GET = withAuth<{ source: string; name: string }>(async (_req, session, context) => {
  const { source, name } = await (context?.params ?? Promise.resolve({ source: '', name: '' }));
  return NextResponse.json({ data: await fetchPlugin(session.accessToken, source, name) });
});
