import 'server-only';
import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { createMemory, listMemories } from '@keelgate/server/memories-client';
import type { MemoryWrite } from '@keelgate/shared/api';

/** The two parameters that name an owner. keelgate-agents refuses none and both. */
const OWNER = ['agent_type_id', 'repository'];

// GET /api/agents/memories?agent_type_id= or ?repository= returns the memories of one owner.
export const GET = withAuth(async (req, session) => {
  const query = new URL(req.url).searchParams;
  const owner = new URLSearchParams();
  for (const key of OWNER) {
    const value = query.get(key);
    if (value) owner.set(key, value);
  }
  try {
    return NextResponse.json(await listMemories(session.accessToken, owner));
  } catch (err) {
    return refusal(err);
  }
});

// POST /api/agents/memories adds a memory that a person wrote.
export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject<MemoryWrite>(req);
  try {
    return NextResponse.json(await createMemory(session.accessToken, body), { status: 201 });
  } catch (err) {
    return refusal(err);
  }
});
