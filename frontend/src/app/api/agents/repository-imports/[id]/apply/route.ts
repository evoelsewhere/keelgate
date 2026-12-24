/** POST /api/agents/repository-imports/{id}/apply: read the branch again and apply it now. */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { applyImport } from '@keelgate/server/repository-imports-client';

export const POST = withAuth<{ id: string }>(async (req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  const body = await readJsonObject<{ take_over?: string[] }>(req, { optional: true });
  try {
    return NextResponse.json(await applyImport(session.accessToken, id, body));
  } catch (err) {
    return refusal(err);
  }
});
