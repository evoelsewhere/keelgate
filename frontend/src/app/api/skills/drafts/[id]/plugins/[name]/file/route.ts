/**
 * /api/skills/drafts/[id]/plugins/[name]/file: the text of one file of a previewed skill.
 *
 * GET ?skill=&file=
 *     200 { data: SkillFile }
 *     4xx, 502 { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchSkillDraftFile } from '@keelgate/server/skills-client';

export const GET = withAuth<{ id: string; name: string }>(
  async (req: NextRequest, session, context) => {
    const { id, name } = await (context?.params ?? Promise.resolve({ id: '', name: '' }));
    const query = req.nextUrl.searchParams;
    return NextResponse.json({
      data: await fetchSkillDraftFile(
        session.accessToken,
        id,
        name,
        query.get('skill') ?? '',
        query.get('file') ?? '',
      ),
    });
  },
);
