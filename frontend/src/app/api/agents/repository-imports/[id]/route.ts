/** /api/agents/repository-imports/{id}: read it, turn the sync on or off, and disconnect the repository. */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import {
  disconnectImport,
  followImport,
  getImport,
} from '@keelgate/server/repository-imports-client';

export const GET = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    return NextResponse.json(await getImport(session.accessToken, id));
  } catch (err) {
    return refusal(err);
  }
});

export const PATCH = withAuth<{ id: string }>(async (req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  const body = await readJsonObject<{ follow?: boolean }>(req);
  try {
    return NextResponse.json(await followImport(session.accessToken, id, body));
  } catch (err) {
    return refusal(err);
  }
});

export const DELETE = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    await disconnectImport(session.accessToken, id);
    return new NextResponse(null, { status: 204 });
  } catch (err) {
    return refusal(err);
  }
});
