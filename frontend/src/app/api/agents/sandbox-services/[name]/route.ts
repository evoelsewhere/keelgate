/** /api/agents/sandbox-services/{name}: change and delete one service. */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { deleteService, updateService } from '@keelgate/server/sandbox-services-client';
import type { TeamServiceRequest } from '@keelgate/shared/api';

export const PATCH = withAuth<{ name: string }>(async (req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  const body = await readJsonObject<TeamServiceRequest>(req);
  try {
    return NextResponse.json(await updateService(session.accessToken, name, body));
  } catch (err) {
    return refusal(err);
  }
});

export const DELETE = withAuth<{ name: string }>(async (_req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  try {
    await deleteService(session.accessToken, name);
    return new NextResponse(null, { status: 204 });
  } catch (err) {
    return refusal(err);
  }
});
