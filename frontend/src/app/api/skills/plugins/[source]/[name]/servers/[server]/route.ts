/**
 * /api/skills/plugins/[source]/[name]/servers/[server]: ties a plugin's remote server to an MCP
 * server of the tool gateway.
 *
 * PUT PluginConnectRequest  200 { data: PluginDetail }
 * DELETE                    200 { data: PluginDetail }
 *     4xx { code, message }  skills-service's refusal, such as 409 for a changed digest
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { connectPluginServer, disconnectPluginServer } from '@keelgate/server/skills-client';

type Params = { source: string; name: string; server: string };
const NONE: Params = { source: '', name: '', server: '' };

export const PUT = withAuth<Params>(async (req: NextRequest, session, context) => {
  const { source, name, server } = await (context?.params ?? Promise.resolve(NONE));
  const body = await readJsonObject<Record<string, unknown>>(req);
  if (typeof body.server !== 'string' || !body.server || typeof body.digest !== 'string') {
    return NextResponse.json(
      { code: 'invalid_request', message: 'Invalid server request.' },
      { status: 400 },
    );
  }
  const data = await connectPluginServer(session.accessToken, source, name, server, {
    server: body.server,
    digest: body.digest,
  });
  return NextResponse.json({ data });
});

export const DELETE = withAuth<Params>(async (_req, session, context) => {
  const { source, name, server } = await (context?.params ?? Promise.resolve(NONE));
  const data = await disconnectPluginServer(session.accessToken, source, name, server);
  return NextResponse.json({ data });
});
