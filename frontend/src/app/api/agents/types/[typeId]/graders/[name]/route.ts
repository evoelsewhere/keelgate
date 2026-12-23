import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { deleteGrader, replaceGrader } from '@keelgate/server/graders-client';
import type { GraderBody } from '@keelgate/shared/api';
import { fetchAgentGrader } from '@keelgate/server/agents-client';
import { ApiError } from '@keelgate/server/client';

type Params = { typeId: string; name: string };

// GET /api/agents/types/{typeId}/graders/{name} returns one Grader with its spec and flagged runs.
export const GET = withAuth(
  async (_req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { typeId, name } = await (context?.params ?? Promise.resolve({ typeId: '', name: '' }));
    try {
      const grader = await fetchAgentGrader(session.accessToken, typeId, name);
      if (!grader) {
        return NextResponse.json(
          { code: 'not_found', message: 'Grader not found' },
          { status: 404 },
        );
      }
      return NextResponse.json(grader);
    } catch (err) {
      if (err instanceof ApiError) {
        return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
      }
      throw err;
    }
  },
);

export const PUT = withAuth<Params>(async (req, session, context) => {
  const { typeId, name } = await (context?.params ?? Promise.resolve({ typeId: '', name: '' }));
  const body = await readJsonObject<GraderBody>(req);
  try {
    return NextResponse.json(await replaceGrader(session.accessToken, typeId, name, body));
  } catch (err) {
    return refusal(err);
  }
});

export const DELETE = withAuth<Params>(async (_req, session, context) => {
  const { typeId, name } = await (context?.params ?? Promise.resolve({ typeId: '', name: '' }));
  try {
    await deleteGrader(session.accessToken, typeId, name);
    return new NextResponse(null, { status: 204 });
  } catch (err) {
    return refusal(err);
  }
});
