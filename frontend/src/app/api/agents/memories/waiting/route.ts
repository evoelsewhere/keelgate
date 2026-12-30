import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { listWaitingMemories } from '@keelgate/server/memories-client';

// GET /api/agents/memories/waiting returns the agents and repositories with proposals that wait for a person.
export const GET = withAuth(async (_req, session) => {
  try {
    return NextResponse.json(await listWaitingMemories(session.accessToken));
  } catch (err) {
    return refusal(err);
  }
});
