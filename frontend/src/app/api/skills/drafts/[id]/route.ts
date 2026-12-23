/**
 * /api/skills/drafts/[id]: one preview of the person who started it.
 *
 * GET 200 { data: SkillDraft }
 *     404 { code: 'not_found', message }  unknown or older than an hour
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchSkillDraft } from '@keelgate/server/skills-client';

export const GET = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  return NextResponse.json({ data: await fetchSkillDraft(session.accessToken, id) });
});
