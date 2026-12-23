/**
 * /api/skills/sources/[slug]/archive/[...path]: downloads a skill as a ZIP file.
 *
 * GET 200 the file, always as an attachment
 *     4xx { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchSkillArchive } from '@keelgate/server/skills-client';

export const GET = withAuth<{ slug: string; path: string[] }>(async (_req, session, context) => {
  const { slug, path } = await (context?.params ?? Promise.resolve({ slug: '', path: [] }));
  const upstream = await fetchSkillArchive(session.accessToken, slug, path.join('/'));
  // The files are untrusted: the browser saves them and never renders them.
  const name = path.at(-1)!.replace(/[^A-Za-z0-9._-]+/g, '-');
  return new NextResponse(upstream.body, {
    headers: {
      'Content-Type': 'application/zip',
      'Content-Disposition': `attachment; filename="${name}.zip"`,
      'X-Content-Type-Options': 'nosniff',
      'Cache-Control': 'no-store',
    },
  });
});
