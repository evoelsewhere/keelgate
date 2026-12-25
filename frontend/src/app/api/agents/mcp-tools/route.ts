import 'server-only';
import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { ApiError } from '@keelgate/server/client';
import { listMcpServers, listMcpTools } from '@keelgate/server/mcp-client';

// GET /api/agents/mcp-tools — the governed MCP tool catalog (servers + tools with
// their mcp:<server>:<tool>:use scopes), read from the tool-gateway. Powers the
// agent's fine-grained MCP tool-grant picker. Session forwarded by withAuth.
export const GET = withAuth(async (_req, session) => {
  try {
    const [servers, catalog] = await Promise.all([
      listMcpServers(session.accessToken),
      listMcpTools(session.accessToken),
    ]);
    return NextResponse.json({ servers, catalog });
  } catch (err) {
    // A refusal is passed through so the picker says so, and so is an outage: an
    // empty catalog would say that there are none. The agent form renders either way.
    if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
      return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
    }
    return NextResponse.json(
      { code: 'upstream_error', message: 'Could not load MCP servers. Try again.' },
      { status: 502 },
    );
  }
});
