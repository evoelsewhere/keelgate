import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { previewRouting } from '@keelgate/server/triggers-client';
import type { TriggerRoutingPreviewRequest } from '@keelgate/shared/api';

// POST /api/triggers/routing/preview: what a router would choose. It starts
// nothing. The upstream checks the body and the caller's rights.
export const POST = withAuth(async (req: NextRequest, session) => {
  const body = await readJsonObject<TriggerRoutingPreviewRequest>(req);
  const decision = await previewRouting(session.accessToken, body as TriggerRoutingPreviewRequest);
  return NextResponse.json({ data: decision });
});
