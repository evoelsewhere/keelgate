/**
 * /api/skills/library: one page of the library, skills and plugins in one order.
 *
 * GET ?type=skills|plugins&source=&used=yes|no&favourites=1&search=&page=
 *     200 { data: LibraryPage }  what could not be read is in `failures`, beside the rest
 *     4xx, 5xx { code: 'upstream_error', message }  neither kind could be read, or not who uses it
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { readPreferences } from '../../../(dashboard)/_preferences/preferences-server';
import { loadLibrary } from '../../../(dashboard)/catalogs/_services/library-server';
import { toBrowse } from '../../../(dashboard)/catalogs/_types';

export const GET = withAuth(async (req: NextRequest, session) => {
  const browse = toBrowse(Object.fromEntries(req.nextUrl.searchParams));
  // The favourites are the stored ones, not what a request says they are.
  const favourites =
    browse.show === 'favourites'
      ? ((await readPreferences(session.accessToken))?.skills.favouriteSkills ?? null)
      : [];

  const result = await loadLibrary(session.accessToken, browse, favourites);
  if (!result.ok) {
    return NextResponse.json(
      { code: 'upstream_error', message: result.message },
      { status: result.status },
    );
  }
  return NextResponse.json({ data: result.data });
});
