/** GET /api/policy/factories/{id}/people: who has which access to a factory, with the names of people. */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { listPeople } from '@keelgate/server/factory-people-client';
import { resolveUserDisplayNames } from '@keelgate/server/services/identity-server';

export const GET = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    const found = (await listPeople(session.accessToken, id))!;
    const names = await resolveUserDisplayNames(
      session.accessToken,
      [...found.people, ...found.wider].map((p) => p.principal_id),
    );
    return NextResponse.json({ ...found, names: Object.fromEntries(names) });
  } catch (err) {
    return refusal(err);
  }
});
