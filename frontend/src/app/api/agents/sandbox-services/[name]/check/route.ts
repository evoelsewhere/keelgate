/** POST /api/agents/sandbox-services/{name}/check reads the tag of a saved service again. */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { recheckService } from '@keelgate/server/sandbox-services-client';

export const POST = withAuth<{ name: string }>(async (_req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  try {
    return NextResponse.json(await recheckService(session.accessToken, name));
  } catch (err) {
    return refusal(err);
  }
});
