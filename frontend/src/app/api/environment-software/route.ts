/**
 * /api/environment-software: the software catalogue and its templates.
 *
 * GET  200 { data: SoftwareCatalog }
 *      4xx { code, message }  the upstream refusal
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { getEnvironmentSoftware } from '@keelgate/server/environments-client';
import { withAuth } from '@keelgate/server/route-helpers';

export const GET = withAuth(async (_req, session) => {
  return NextResponse.json({ data: await getEnvironmentSoftware(session.accessToken) });
});
