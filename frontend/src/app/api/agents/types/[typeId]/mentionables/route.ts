import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { agentsClient } from '@keelgate/server/agents-client';
import { ApiError } from '@keelgate/server/client';
import { segment } from '@keelgate/server/path-segment';

type Params = { typeId: string };

// GET /api/agents/types/{typeId}/mentionables?q=&kind=&run= lists what a message can tag.
export const GET = withAuth(
  async (req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { typeId } = await (context?.params ?? Promise.resolve({ typeId: '' }));
    const asked = req.nextUrl.searchParams;
    const query = new URLSearchParams();
    for (const name of ['q', 'kind', 'run']) {
      const value = asked.get(name);
      if (value) query.set(name, value);
    }
    try {
      const data = await agentsClient(session.accessToken).get<unknown>(
        `/api/v1/agent-types/${segment(typeId)}/mentionables?${query.toString()}`,
        // The search before this one is dropped by the browser; drop it upstream too.
        req.signal,
      );
      return NextResponse.json(data);
    } catch (err) {
      if (err instanceof ApiError) {
        return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
      }
      throw err;
    }
  },
);
