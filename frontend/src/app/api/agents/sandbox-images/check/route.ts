/** POST /api/agents/sandbox-images/check reads a reference and its login, and saves nothing. */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { checkImageReference } from '@keelgate/server/sandbox-images-client';
import type { SandboxImageRequest } from '@keelgate/shared/api';

export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject<SandboxImageRequest>(req);
  try {
    return NextResponse.json(await checkImageReference(session.accessToken, body));
  } catch (err) {
    return refusal(err);
  }
});
