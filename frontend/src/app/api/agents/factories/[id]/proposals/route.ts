/** /api/agents/factories/{id}/proposals: a pull request that changes an agent or a trigger of a factory. */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { proposeChange } from '@keelgate/server/factories-client';
import type { FactoryProposalRequest } from '@keelgate/shared/api';

export const POST = withAuth<{ id: string }>(async (req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  const body = await readJsonObject<FactoryProposalRequest>(req);
  try {
    return NextResponse.json(await proposeChange(session.accessToken, id, body), { status: 201 });
  } catch (err) {
    return refusal(err);
  }
});
