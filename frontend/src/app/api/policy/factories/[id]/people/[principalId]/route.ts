/** /api/policy/factories/{id}/people/{principalId}: gives a person a role in a factory, or takes it away. */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { removeRole, setRole } from '@keelgate/server/factory-people-client';
import type { FactoryRole } from '@keelgate/shared/api';

type Params = { id: string; principalId: string };
const NONE: Params = { id: '', principalId: '' };

export const PUT = withAuth<Params>(async (req, session, context) => {
  const { id, principalId } = await (context?.params ?? Promise.resolve(NONE));
  const { role } = await readJsonObject<{ role?: FactoryRole }>(req);
  try {
    return NextResponse.json(
      await setRole(session.accessToken, id, principalId, { ...(role && { role }) }),
    );
  } catch (err) {
    return refusal(err);
  }
});

export const DELETE = withAuth<Params>(async (_req, session, context) => {
  const { id, principalId } = await (context?.params ?? Promise.resolve(NONE));
  try {
    await removeRole(session.accessToken, id, principalId);
    return new NextResponse(null, { status: 204 });
  } catch (err) {
    return refusal(err);
  }
});
