import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchRuntimeCapacity } from '@keelgate/server/agents-client';

/** GET /api/runtime-capacity: the memory agents may hold on the host, and what holds it. */
export const GET = withAuth(async (_req, session) =>
  NextResponse.json({ data: await fetchRuntimeCapacity(session.accessToken) }),
);
