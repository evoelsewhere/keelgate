import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { deleteSource, getSource, updateSource } from '@keelgate/server/triggers-client';
import type { WebhookSourceUpdateRequest } from '@keelgate/shared/api';

type Params = { id: string };

// GET /api/trigger-sources/[id]: the source, with how much it accepted and why it refused the rest.
export const GET = withAuth(
  async (_req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
    return NextResponse.json({ data: await getSource(session.accessToken, id) });
  },
);

// PATCH /api/trigger-sources/[id]: enable/disable, rotate the signing secret
// with the new secret for a provider that issues it, or replace a generic
// source's attribution.
export const PATCH = withAuth(
  async (req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
    const body = await readJsonObject<WebhookSourceUpdateRequest>(req);
    const updated = await updateSource(session.accessToken, id, {
      enabled: body.enabled,
      rotate_secret: body.rotate_secret,
      ...(body.signing_secret !== undefined && { signing_secret: body.signing_secret }),
      ...(body.attribution !== undefined && { attribution: body.attribution }),
    });
    return NextResponse.json({ data: updated });
  },
);

// DELETE /api/trigger-sources/[id] removes a source (204). Its triggers stay with no source.
export const DELETE = withAuth(
  async (_req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
    await deleteSource(session.accessToken, id);
    return new NextResponse(null, { status: 204 });
  },
);
