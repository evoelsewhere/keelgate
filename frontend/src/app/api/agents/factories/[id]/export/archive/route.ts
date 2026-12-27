/** /api/agents/factories/{id}/export/archive: the files of a factory as a ZIP, always as an attachment. */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { getArchive } from '@keelgate/server/factories-client';

export const GET = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    const upstream = await getArchive(session.accessToken, id);
    return new NextResponse(upstream.body, {
      headers: {
        'Content-Type': 'application/zip',
        'Content-Disposition': 'attachment; filename="factory.zip"',
        'X-Content-Type-Options': 'nosniff',
        'Cache-Control': 'no-store',
      },
    });
  } catch (err) {
    return refusal(err);
  }
});
