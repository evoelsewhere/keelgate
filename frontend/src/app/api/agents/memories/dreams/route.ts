import 'server-only';
import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { readDreams, setDreams } from '@keelgate/server/memories-client';
import type { DreamSettings } from '@keelgate/shared/api';

// GET /api/agents/memories/dreams returns the settings of the nightly tidying and its latest nights.
export const GET = withAuth(async (_req, session) => {
  try {
    return NextResponse.json(await readDreams(session.accessToken));
  } catch (err) {
    return refusal(err);
  }
});

// PUT /api/agents/memories/dreams changes the settings.
export const PUT = withAuth(async (req, session) => {
  const body = await readJsonObject<DreamSettings>(req);
  try {
    await setDreams(session.accessToken, body);
    return new NextResponse(null, { status: 204 });
  } catch (err) {
    return refusal(err);
  }
});
