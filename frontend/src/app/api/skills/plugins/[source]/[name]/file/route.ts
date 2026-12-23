/**
 * /api/skills/plugins/[source]/[name]/file: one file of a plugin. Always JSON, so no address of the
 * console serves a plugin's file with a type of its own.
 *
 * GET ?path=
 *     200 { data: SkillFile }  never cached
 *     4xx, 502 { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { NO_STORE, withAuth } from '@keelgate/server/route-helpers';
import { fetchPluginFile } from '@keelgate/server/skills-client';

export const GET = withAuth<{ source: string; name: string }>(
  async (req: NextRequest, session, context) => {
    const { source, name } = await (context?.params ?? Promise.resolve({ source: '', name: '' }));
    const path = req.nextUrl.searchParams.get('path') ?? '';
    const data = await fetchPluginFile(session.accessToken, source, name, path);
    return NextResponse.json({ data }, NO_STORE);
  },
);
