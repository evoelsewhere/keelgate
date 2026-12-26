import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchTicketTime } from '@keelgate/server/agents-client';
import { ApiError } from '@keelgate/server/client';

type Params = { ticketId: string };

/**
 * GET /api/agents/runs/tickets/{ticketId}/time
 *
 * 200 { data: TicketTime }: where the time of the ticket went, over the runs the caller may read.
 */
export const GET = withAuth(
  async (_req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { ticketId } = await (context?.params ?? Promise.resolve({ ticketId: '' }));
    try {
      return NextResponse.json({ data: await fetchTicketTime(session.accessToken, ticketId) });
    } catch (err) {
      if (err instanceof ApiError) {
        return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
      }
      throw err;
    }
  },
);
