/**
 * /api/skills/drafts/[id]/plugins/[name]: one plugin of a preview, read on first use, with the old
 * and new contents of its changed files.
 *
 * GET 200 { data: SkillDraftPlugin }
 *     4xx, 502 { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchSkillDraftPlugin } from '@keelgate/server/skills-client';

export const GET = withAuth<{ id: string; name: string }>(async (_req, session, context) => {
  const { id, name } = await (context?.params ?? Promise.resolve({ id: '', name: '' }));
  return NextResponse.json({ data: await fetchSkillDraftPlugin(session.accessToken, id, name) });
});
