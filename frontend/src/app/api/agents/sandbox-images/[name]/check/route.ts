/** POST /api/agents/sandbox-images/{name}/check reads the tag of a saved image again. */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { recheckImage } from '@keelgate/server/sandbox-images-client';

export const POST = withAuth<{ name: string }>(async (_req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  try {
    return NextResponse.json(await recheckImage(session.accessToken, name));
  } catch (err) {
    return refusal(err);
  }
});
