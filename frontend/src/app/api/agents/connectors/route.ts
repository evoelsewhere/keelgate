import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { ApiError } from '@keelgate/server/client';
import { listConnections } from '@keelgate/server/connections-client';

// GET /api/agents/connectors — the catalog of the tenant's registered
// connections (name + grantable actions), read from keelgate-agents (the service
// that serves the connection catalog over the mesh), session forwarded by withAuth.
export const GET = withAuth(async (_req, session) => {
  try {
    const connections = await listConnections(session.accessToken);
    return NextResponse.json({ data: connections });
  } catch (err) {
    // A refusal is passed through so the picker says so, and so is an outage: an
    // empty catalog would say that there are none. The agent form renders either way.
    if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
      return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
    }
    return NextResponse.json(
      { code: 'upstream_error', message: 'Could not load connections. Try again.' },
      { status: 502 },
    );
  }
});
