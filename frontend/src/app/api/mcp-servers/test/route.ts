/**
 * POST /api/mcp-servers/test: the tool gateway connects to a server and lists
 * its tools. Takes typed values or the name of a saved server; stores nothing.
 */
import 'server-only';

import { forwardMcpTest } from '@keelgate/server/console-items';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';

export const POST = withAuth(async (req, session) =>
  forwardMcpTest(session.accessToken, await readJsonObject(req)),
);
