/**
 * /api/skills/sources: BFF proxy for the tenant's skill sources.
 *
 * GET 200 { data: SkillSourceSummary[] }
 *     4xx { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchSkillSources } from '@keelgate/server/skills-client';

export const GET = withAuth(async (_req, session) => {
  const { sources } = await fetchSkillSources(session.accessToken);
  return NextResponse.json({ data: sources });
});
