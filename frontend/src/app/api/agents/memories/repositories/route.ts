import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { listMemoryRepositories } from '@keelgate/server/memories-client';

// GET /api/agents/memories/repositories returns the repositories that have memories.
export const GET = withAuth(async (_req, session) => {
  try {
    return NextResponse.json(await listMemoryRepositories(session.accessToken));
  } catch (err) {
    return refusal(err);
  }
});
