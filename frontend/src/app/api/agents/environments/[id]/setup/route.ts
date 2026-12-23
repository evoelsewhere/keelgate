/**
 * /api/agents/environments/{id}/setup: what the environment's setup script did.
 *
 * GET     200 { data: SetupResult[] }
 * DELETE  204, clears what is kept
 *         4xx { code, message }  the upstream refusal
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { ApiError } from '@keelgate/server/client';
import { clearEnvironmentSetups, getEnvironmentSetups } from '@keelgate/server/environments-client';
import { withAuth } from '@keelgate/server/route-helpers';

type Params = { id: string };

const refused = (err: unknown) => {
  if (err instanceof ApiError) {
    return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
  }
  throw err;
};

export const GET = withAuth(
  async (_req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
    try {
      return NextResponse.json({ data: await getEnvironmentSetups(session.accessToken, id) });
    } catch (err) {
      return refused(err);
    }
  },
);

export const DELETE = withAuth(
  async (_req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
    try {
      await clearEnvironmentSetups(session.accessToken, id);
      return new NextResponse(null, { status: 204 });
    } catch (err) {
      return refused(err);
    }
  },
);
