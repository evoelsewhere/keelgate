/** POST /api/agents/sandbox-service-check reads a reference and its login, and saves nothing. */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { checkServiceReference } from '@keelgate/server/sandbox-services-client';
import type { TeamServiceRequest } from '@keelgate/shared/api';

export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject<TeamServiceRequest>(req);
  try {
    return NextResponse.json(await checkServiceReference(session.accessToken, body));
  } catch (err) {
    return refusal(err);
  }
});
