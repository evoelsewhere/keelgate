/**
 * /api/integrations/setups: BFF proxy for the unfinished setups.
 *
 * GET 200 { data: IntegrationSetupsResponse }
 *     401 { code: 'unauthorized', message }
 *     4xx, 5xx { code, message }  the upstream refusal or failure
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { loadIntegrationSetups } from '../../../(dashboard)/integrations/_services/integrations-server';

export const GET = withAuth(async (_req, session) =>
  NextResponse.json({ data: await loadIntegrationSetups(session.accessToken) }),
);
