import 'server-only';
import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { changeCase, removeCase } from '@keelgate/server/evals-client';
import type { CaseChange } from '@keelgate/shared/api';

type Params = { id: string };

// PUT /api/agents/eval-cases/{id} replaces the content of a case. A copy that somebody changed since answers 409.
export const PUT = withAuth<Params>(async (req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  const body = await readJsonObject<CaseChange>(req);
  try {
    return NextResponse.json(await changeCase(session.accessToken, id, body));
  } catch (err) {
    return refusal(err);
  }
});

// DELETE /api/agents/eval-cases/{id} takes a case out of the set.
export const DELETE = withAuth<Params>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    await removeCase(session.accessToken, id);
    return new NextResponse(null, { status: 204 });
  } catch (err) {
    return refusal(err);
  }
});
