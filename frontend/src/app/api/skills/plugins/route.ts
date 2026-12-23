/**
 * /api/skills/plugins: BFF proxy for the tenant's plugins.
 *
 * GET ?search=&source=
 *     200 { data: PluginSummary[] }
 *     4xx, 502 { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchPlugins } from '@keelgate/server/skills-client';

export const GET = withAuth(async (req: NextRequest, session) => {
  const query = req.nextUrl.searchParams;
  const { plugins } = await fetchPlugins(session.accessToken, {
    search: query.get('search') ?? '',
    source: query.get('source') ?? '',
  });
  return NextResponse.json({ data: plugins });
});
