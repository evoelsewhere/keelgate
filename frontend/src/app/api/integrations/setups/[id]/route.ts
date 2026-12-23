/**
 * /api/integrations/setups/{id}: cancels an unfinished setup.
 *
 * DELETE 204
 *        401 { code: 'unauthorized', message }
 *        4xx, 5xx { code, message }  the upstream refusal or failure
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { cancelIntegrationSetup } from '../../../../(dashboard)/integrations/_services/integrations-server';

export const DELETE = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  await cancelIntegrationSetup(session.accessToken, id);
  return new NextResponse(null, { status: 204 });
});
