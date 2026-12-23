/**
 * /api/integration-setups/{provider}/{id}/finish: takes the form, has it tested with the provider
 * and creates the integration. The body carries credentials, so it is not logged and no answer
 * repeats it.
 *
 * POST ProviderSetupForm
 *      200 { data: ProviderSetupFinish }
 *      400, 429, 502 { code: 'integration_check_failed', message, details: { field, reason, scopes? } }
 *      401 { code: 'unauthorized', message }
 *      403, 404, 409 { code, message }  no such setup, or the name or host is taken
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { finishProviderSetup } from '../../../../../(dashboard)/integrations/_services/integrations-server';

export const POST = withAuth<{ provider: string; id: string }>(async (req, session, context) => {
  const { provider, id } = await (context?.params ?? Promise.resolve({ provider: '', id: '' }));
  const body = await readJsonObject(req);
  return NextResponse.json({
    data: await finishProviderSetup(session.accessToken, provider, id, body),
  });
});
