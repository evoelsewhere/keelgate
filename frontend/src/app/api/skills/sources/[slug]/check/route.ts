/**
 * /api/skills/sources/[slug]/check: looks for a newer version.
 *
 * POST 200 { data: CheckSkillSourceResponse }  `draft` is null when the source is up to date
 *      4xx, 502 { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { checkSkillSource } from '@keelgate/server/skills-client';

export const POST = withAuth<{ slug: string }>(async (_req, session, context) => {
  const { slug } = await (context?.params ?? Promise.resolve({ slug: '' }));
  return NextResponse.json({ data: await checkSkillSource(session.accessToken, slug) });
});
