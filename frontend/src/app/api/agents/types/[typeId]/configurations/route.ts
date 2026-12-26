import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { listConfigurations } from '@keelgate/server/configurations-client';

type Params = { typeId: string };

// GET /api/agents/types/{typeId}/configurations returns the versions the agent's runs had.
export const GET = withAuth<Params>(async (_req, session, context) => {
  const { typeId } = await (context?.params ?? Promise.resolve({ typeId: '' }));
  try {
    return NextResponse.json(await listConfigurations(session.accessToken, typeId));
  } catch (err) {
    return refusal(err);
  }
});
