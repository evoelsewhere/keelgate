/**
 * /api/environment-sizes: the environment sizes, the presets and what the server has.
 *
 * GET  200 { data: EnvironmentSizeReport }
 *      4xx { code, message }  the upstream refusal
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { getEnvironmentSizes } from '@keelgate/server/environments-client';
import { withAuth } from '@keelgate/server/route-helpers';

export const GET = withAuth(async (_req, session) => {
  return NextResponse.json({ data: await getEnvironmentSizes(session.accessToken) });
});
