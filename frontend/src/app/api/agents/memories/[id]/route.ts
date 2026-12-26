import 'server-only';
import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { changeMemory } from '@keelgate/server/memories-client';
import type { MemoryChange } from '@keelgate/shared/api';

type Params = { id: string };

// PATCH /api/agents/memories/{id} edits a memory or decides on it. A version that is no longer the
// stored one answers 409.
export const PATCH = withAuth<Params>(async (req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  const body = await readJsonObject<MemoryChange>(req);
  try {
    return NextResponse.json(await changeMemory(session.accessToken, id, body));
  } catch (err) {
    return refusal(err);
  }
});
