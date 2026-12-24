/** GET /api/agents/repository-import-branches?connection=name&repository=owner/name: its branches. */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { listBranches } from '@keelgate/server/repository-imports-client';

export const GET = withAuth(async (req, session) => {
  const query = new URL(req.url).searchParams;
  try {
    return NextResponse.json(
      await listBranches(
        session.accessToken,
        query.get('connection') ?? '',
        query.get('repository') ?? '',
      ),
    );
  } catch (err) {
    return refusal(err);
  }
});
