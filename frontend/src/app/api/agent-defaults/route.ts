/**
 * /api/agent-defaults: the tenant's defaults for agents.
 *
 * GET               200 { data: AgentDefaults }
 * PUT AgentDefaults 200 { data: AgentDefaults }
 *     400 { code: 'invalid_request' | 'bad_request', message }
 *     4xx { code, message }  keelgate-agents' refusal, passed through
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { agentsClient } from '@keelgate/server/agents-client';
import type { AgentDefaults } from '@keelgate/shared/api';

const PATH = '/api/v1/agent-defaults';

export const GET = withAuth(async (_req, session) =>
  NextResponse.json({ data: await agentsClient(session.accessToken).get<AgentDefaults>(PATH) }),
);

export const PUT = withAuth(async (req: NextRequest, session) => {
  const { repository_content } = await readJsonObject<Record<string, unknown>>(req);
  if (typeof repository_content !== 'boolean') {
    return NextResponse.json(
      { code: 'invalid_request', message: 'Invalid agent defaults.' },
      { status: 400 },
    );
  }
  const client = agentsClient(session.accessToken);
  return NextResponse.json({
    data: await client.put<AgentDefaults>(PATH, { repository_content }),
  });
});
