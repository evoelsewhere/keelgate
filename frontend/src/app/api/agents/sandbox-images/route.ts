/**
 * /api/agents/sandbox-images: BFF proxy for the sandbox images of the tenant.
 *
 * GET  200 { sandbox_images, api_authoring }
 * POST SandboxImageRequest  201 SandboxImageWritten
 *     4xx { code, message, details? }  the upstream refusal
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { createImage, listImages } from '@keelgate/server/sandbox-images-client';
import type { SandboxImageRequest } from '@keelgate/shared/api';

export const GET = withAuth(async (_req, session) => {
  try {
    return NextResponse.json(await listImages(session.accessToken));
  } catch (err) {
    return refusal(err);
  }
});

export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject<SandboxImageRequest>(req);
  try {
    return NextResponse.json(await createImage(session.accessToken, body), { status: 201 });
  } catch (err) {
    return refusal(err);
  }
});
