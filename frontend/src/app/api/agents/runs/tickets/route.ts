import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchTickets } from '@keelgate/server/agents-client';
import { ApiError } from '@keelgate/server/client';

/**
 * GET /api/agents/runs/tickets?limit=&cursor=
 *
 * 200 { data: TicketPage }: the issues and pull requests with runs the caller may read, those that wait for a
 * person first.
 */
export const GET = withAuth(async (req: NextRequest, session) => {
  const { searchParams } = req.nextUrl;
  try {
    const data = await fetchTickets(session.accessToken, {
      limit: searchParams.get('limit'),
      cursor: searchParams.get('cursor'),
    });
    return NextResponse.json({ data });
  } catch (err) {
    if (err instanceof ApiError) {
      return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
    }
    throw err;
  }
});
