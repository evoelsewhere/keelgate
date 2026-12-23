import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { agentsClient } from '@keelgate/server/agents-client';
import { ApiError } from '@keelgate/server/client';
import { listRunsWithNames, pickRunsPageParams } from '@keelgate/server/services/runs-server';
import type { AgentType, StartRunRequest } from '@keelgate/shared/api';
import { segment } from '@keelgate/server/path-segment';

type Params = { typeId: string };

async function resolveAgentTypeId(
  accessToken: string,
  tenantId: string,
  typeId: string,
): Promise<string | null> {
  const client = agentsClient(accessToken);
  try {
    const at = await client.get<AgentType>(`/api/v1/agent-types/${segment(typeId)}`);
    if (at) return at.id;
  } catch (err) {
    if (!(err instanceof ApiError) || err.status !== 404) throw err;
  }
  const list = await client.get<{ agent_types: AgentType[] }>(
    `/api/v1/agent-types?tenant_id=${encodeURIComponent(tenantId)}`,
  );
  return list?.agent_types.find((a) => a.slug === typeId)?.id ?? null;
}

// GET /api/agents/types/{typeId}/runs?state=&limit=&cursor= returns one page of the agent's runs.
export const GET = withAuth(
  async (req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { typeId } = await (context?.params ?? Promise.resolve({ typeId: '' }));
    try {
      const agentTypeId = await resolveAgentTypeId(session.accessToken, session.tenantId, typeId);
      if (!agentTypeId) {
        return NextResponse.json(
          { code: 'not_found', message: 'Agent type not found' },
          { status: 404 },
        );
      }
      const params = pickRunsPageParams(new URL(req.url).searchParams, agentTypeId);
      return NextResponse.json(await listRunsWithNames(session.accessToken, params));
    } catch (err) {
      if (err instanceof ApiError) {
        return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
      }
      throw err;
    }
  },
);

export const POST = withAuth(
  async (req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { typeId } = await (context?.params ?? Promise.resolve({ typeId: '' }));
    const body = await readJsonObject<StartRunRequest>(req, { optional: true });
    try {
      const agentTypeId = await resolveAgentTypeId(session.accessToken, session.tenantId, typeId);
      if (!agentTypeId) {
        return NextResponse.json(
          { code: 'not_found', message: 'Agent type not found' },
          { status: 404 },
        );
      }
      const client = agentsClient(session.accessToken);
      // created_by is intentionally not sent — the backend derives the run creator
      // from the verified platform token, never from the request body.
      const run = await client.post<unknown>('/api/v1/runs', {
        tenant_id: session.tenantId,
        agent_type_id: agentTypeId,
        initial_message: body.task ?? '',
        ...(body.mentions?.length ? { mentions: body.mentions } : {}),
        ...(body.model_id ? { model_id: body.model_id } : {}),
        ...(body.reasoning_effort ? { reasoning_effort: body.reasoning_effort } : {}),
      });
      return NextResponse.json({ data: run }, { status: 201 });
    } catch (err) {
      if (err instanceof ApiError) {
        return NextResponse.json(
          { code: err.code, message: err.message, details: err.details },
          { status: err.status },
        );
      }
      throw err;
    }
  },
);
