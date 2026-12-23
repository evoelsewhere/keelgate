/** /api/agents/sandbox-services: the services of the team's own. */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { createService, listServices } from '@keelgate/server/sandbox-services-client';
import type { TeamServiceRequest } from '@keelgate/shared/api';

export const GET = withAuth(async (_req, session) => {
  try {
    return NextResponse.json(await listServices(session.accessToken));
  } catch (err) {
    return refusal(err);
  }
});

export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject<TeamServiceRequest>(req);
  try {
    return NextResponse.json(await createService(session.accessToken, body), { status: 201 });
  } catch (err) {
    return refusal(err);
  }
});
