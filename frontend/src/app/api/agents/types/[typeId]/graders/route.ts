import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { createGrader } from '@keelgate/server/graders-client';
import type { GraderBody } from '@keelgate/shared/api';
import { fetchAgentGraders } from '@keelgate/server/agents-client';
import { ApiError } from '@keelgate/server/client';

type Params = { typeId: string };

// GET /api/agents/types/{typeId}/graders returns the agent's Graders with their standing.
export const GET = withAuth(
  async (_req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { typeId } = await (context?.params ?? Promise.resolve({ typeId: '' }));
    try {
      return NextResponse.json(
        (await fetchAgentGraders(session.accessToken, typeId)) ?? { graders: [] },
      );
    } catch (err) {
      if (err instanceof ApiError) {
        return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
      }
      throw err;
    }
  },
);

export const POST = withAuth<Params>(async (req, session, context) => {
  const { typeId } = await (context?.params ?? Promise.resolve({ typeId: '' }));
  const body = await readJsonObject<GraderBody>(req);
  try {
    const created = await createGrader(session.accessToken, typeId, body);
    return NextResponse.json(created, { status: 201 });
  } catch (err) {
    return refusal(err);
  }
});
