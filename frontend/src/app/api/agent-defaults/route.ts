/**
 * /api/agent-defaults: the tenant's defaults for agents.
 *
 * GET               200 { data: AgentDefaults }
 * PUT { repository_content?, stage_label_prefix? } 200 { data: AgentDefaults }, what is left out stays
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
  const { repository_content, stage_label_prefix } =
    await readJsonObject<Record<string, unknown>>(req);
  const change = {
    ...(typeof repository_content === 'boolean' && { repository_content }),
    ...(typeof stage_label_prefix === 'string' && { stage_label_prefix }),
  };
  if (Object.keys(change).length === 0) {
    return NextResponse.json(
      { code: 'invalid_request', message: 'Invalid agent defaults.' },
      { status: 400 },
    );
  }
  const client = agentsClient(session.accessToken);
  return NextResponse.json({ data: await client.put<AgentDefaults>(PATH, change) });
});
