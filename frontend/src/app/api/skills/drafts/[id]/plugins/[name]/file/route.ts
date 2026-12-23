/**
 * /api/skills/drafts/[id]/plugins/[name]/file: one file of a previewed plugin or of one of its skills.
 *
 * GET ?skill=&file=
 *     200 { data: SkillFile }
 *     4xx, 502 { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { NO_STORE, withAuth } from '@keelgate/server/route-helpers';
import { fetchSkillDraftFile } from '@keelgate/server/skills-client';

export const GET = withAuth<{ id: string; name: string }>(
  async (req: NextRequest, session, context) => {
    const { id, name } = await (context?.params ?? Promise.resolve({ id: '', name: '' }));
    const query = req.nextUrl.searchParams;
    const data = await fetchSkillDraftFile(
      session.accessToken,
      id,
      name,
      // An empty skill reads a file of the plugin.
      query.get('skill') ?? '',
      query.get('file') ?? '',
    );
    return NextResponse.json({ data }, NO_STORE);
  },
);
