/**
 * /api/skills: BFF proxy for one page of the skills of every source, for the bundle wizard's picker.
 * The library has a route of its own.
 *
 * GET ?search=&page=
 *     200 { data: SkillsPage }
 *     4xx { code: 'upstream_error', message }  upstream refusal
 *     502 { code: 'upstream_error', message }  Marketplace unavailable, with the reason
 *     500 { code: 'upstream_error', message }  any other upstream failure
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { loadSkills } from '../../(dashboard)/catalogs/_services/skills-server';
import { toPage, toSearch } from '../../(dashboard)/catalogs/_types';

export const GET = withAuth(async (req: NextRequest, session) => {
  const query = req.nextUrl.searchParams;
  const result = await loadSkills(session.accessToken, {
    search: toSearch(query.get('search')),
    page: toPage(query.get('page')),
  });
  if (!result.ok) {
    return NextResponse.json(
      { code: 'upstream_error', message: result.message },
      { status: result.status },
    );
  }
  return NextResponse.json({ data: result.data });
});
