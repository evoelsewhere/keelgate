import 'server-only';
import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { createCase } from '@keelgate/server/evals-client';
import type { CaseBody } from '@keelgate/shared/api';

type Params = { typeId: string };

// POST /api/agents/types/{typeId}/evals/cases adds a case. keelgate-agents then prepares its folder.
export const POST = withAuth<Params>(async (req, session, context) => {
  const { typeId } = await (context?.params ?? Promise.resolve({ typeId: '' }));
  const body = await readJsonObject<CaseBody & { from_run_id?: string }>(req);
  try {
    return NextResponse.json(await createCase(session.accessToken, typeId, body), { status: 201 });
  } catch (err) {
    return refusal(err);
  }
});
