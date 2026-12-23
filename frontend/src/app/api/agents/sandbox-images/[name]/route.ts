/**
 * /api/agents/sandbox-images/{name}: change and delete one console image.
 *
 * PATCH  SandboxImageRequest  200 SandboxImageWritten
 * DELETE 204
 *     4xx { code, message, details? }  the upstream refusal
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { deleteImage, updateImage } from '@keelgate/server/sandbox-images-client';
import type { SandboxImageRequest } from '@keelgate/shared/api';

export const PATCH = withAuth<{ name: string }>(async (req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  const body = await readJsonObject<SandboxImageRequest>(req);
  try {
    return NextResponse.json(await updateImage(session.accessToken, name, body));
  } catch (err) {
    return refusal(err);
  }
});

export const DELETE = withAuth<{ name: string }>(async (_req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  try {
    await deleteImage(session.accessToken, name);
    return new NextResponse(null, { status: 204 });
  } catch (err) {
    return refusal(err);
  }
});
